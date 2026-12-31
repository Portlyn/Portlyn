package acme

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"portlyn/internal/domain"
)

const (
	// A provider may need most of an hour until two new records are visible.
	jobTimeout  = time.Hour
	jobParallel = 4
)

// jobs are the attempts that run in the background.
type jobs struct {
	ctx    context.Context
	cancel context.CancelFunc
	slots  chan struct{}
	wg     sync.WaitGroup

	mu      sync.Mutex
	running map[uint]bool
}

func (j *jobs) init() {
	j.ctx, j.cancel = context.WithCancel(context.Background())
	j.slots = make(chan struct{}, jobParallel)
	j.running = map[uint]bool{}
}

func (j *jobs) begin(id uint) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running[id] {
		return false
	}
	j.running[id] = true
	j.wg.Add(1)
	return true
}

func (j *jobs) end(id uint) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.running, id)
	j.wg.Done()
}

// Request works on a certificate in the background and returns at once.
func (m *Manager) Request(id uint) { m.request(id, nil) }

func (m *Manager) request(id uint, stillDue func(*domain.Certificate) bool) {
	if !m.jobs.begin(id) {
		return
	}
	go func() {
		defer m.jobs.end(id)
		select {
		case m.jobs.slots <- struct{}{}:
			defer func() { <-m.jobs.slots }()
		case <-m.jobs.ctx.Done():
			return
		}
		ctx, cancel := context.WithTimeout(m.jobs.ctx, jobTimeout)
		defer cancel()
		if err := m.work(ctx, id, stillDue); err != nil && ctx.Err() == nil {
			m.logger.Error("working on a certificate failed", "certificate_id", id, "error", err)
		}
	}()
}

// work takes the certificate for this hub. Others that share the database leave
// it alone until it is done.
func (m *Manager) work(ctx context.Context, id uint, stillDue func(*domain.Certificate) bool) error {
	lock := fmt.Sprintf("portlyn/certificate/%d", id)
	free, err := m.storage.tryAcquire(ctx, lock)
	if err != nil || !free {
		return err
	}
	defer func() { _ = m.storage.Unlock(context.WithoutCancel(ctx), lock) }()
	for range 3 {
		item, err := m.certificates.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if stillDue != nil && !stillDue(item) {
			return nil
		}
		stillDue = nil
		if _, err := m.SyncCertificate(ctx, item); err != nil {
			return err
		}
		// Somebody may have changed the names in the meantime.
		now, err := m.certificates.GetByID(ctx, id)
		if err != nil || sameRequest(item, now) {
			return err
		}
		if err := m.certificates.SetStatus(ctx, id, domain.CertificateStatusPending); err != nil {
			return err
		}
	}
	return nil
}

func sameRequest(a, b *domain.Certificate) bool {
	provider := func(item *domain.Certificate) uint {
		if item.DNSProviderID == nil {
			return 0
		}
		return *item.DNSProviderID
	}
	return slices.Equal(certificateNames(a), certificateNames(b)) && a.ChallengeType == b.ChallengeType &&
		a.Issuer == b.Issuer && a.Imported == b.Imported && provider(a) == provider(b)
}

// Wait returns when the background work on a certificate has ended, or with the context.
func (m *Manager) Wait(ctx context.Context, id uint) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		item, err := m.certificates.GetByID(ctx, id)
		if err != nil || (item.Status != domain.CertificateStatusPending && item.Status != domain.CertificateStatusRenewing) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Start renews what is due and repeats failed attempts until the context ends.
func (m *Manager) Start(ctx context.Context, renews bool) {
	context.AfterFunc(ctx, m.jobs.cancel)
	if !renews || m.httpMagic == nil {
		return
	}
	m.jobs.wg.Add(1)
	go func() {
		defer m.jobs.wg.Done()
		ticker := time.NewTicker(max(m.cfg.ACMEPollInterval, time.Second))
		defer ticker.Stop()
		for {
			m.RequestDue(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// Stop ends the attempts and waits for them.
func (m *Manager) Stop() {
	m.jobs.cancel()
	done := make(chan struct{})
	go func() {
		m.jobs.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// RequestDue starts everything whose time has come.
func (m *Manager) RequestDue(ctx context.Context) {
	if !m.Active() {
		return
	}
	now := time.Now().UTC()
	items, err := m.certificates.ListDue(ctx, now, now.Add(m.renewWithin()))
	if err != nil {
		if ctx.Err() == nil {
			m.logger.Error("list certificates that are due failed", "error", err)
		}
		return
	}
	for _, item := range items {
		m.request(item.ID, func(fresh *domain.Certificate) bool {
			return !fresh.Imported && (fresh.NextAttemptAt == nil || !fresh.NextAttemptAt.After(time.Now()))
		})
	}
}

// RetryFailed tries again at once where the cause of the failure may be gone.
func (m *Manager) RetryFailed(ctx context.Context, concerns func(domain.Certificate) bool) {
	items, err := m.certificates.List(ctx)
	if err != nil {
		m.logger.Warn("list failed certificates", "error", err)
		return
	}
	for _, item := range items {
		if item.Status != domain.CertificateStatusFailed || item.Imported || !concerns(item) {
			continue
		}
		if err := m.certificates.SetStatus(ctx, item.ID, domain.CertificateStatusPending); err == nil {
			m.Request(item.ID)
		}
	}
}
