package http

import (
	"context"
	"encoding/csv"
	"fmt"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/geoip"
)

const (
	// Shorter than any proxy in between waits for an answer.
	maxLiveWait       = 20 * time.Second
	liveBreath        = 300 * time.Millisecond
	maxExportRows     = 200_000
	exportTimeout     = 5 * time.Minute
	exportFlushEvery  = 1000
	exportTimeFormat  = "2006-01-02 15:04:05"
	formulaCharacters = "=+-@\t\r"
)

func (s *Server) SetAccessLog(recorder *accesslog.Recorder) {
	s.accessLog = recorder
}

func accessLogFilter(r *stdhttp.Request) accesslog.Filter {
	query := r.URL.Query()
	text := func(name string) string { return strings.TrimSpace(query.Get(name)) }
	number := func(name string) uint {
		id, _ := strconv.ParseUint(text(name), 10, strconv.IntSize)
		return uint(id)
	}
	moment := func(name string) time.Time {
		at, _ := time.Parse(time.RFC3339Nano, text(name))
		return at
	}
	filter := accesslog.Filter{
		Host:      text("host"),
		Status:    text("status"),
		Method:    text("method"),
		IP:        text("ip"),
		Query:     text("q"),
		Outcome:   text("outcome"),
		ServiceID: number("service_id"),
		UserID:    number("user_id"),
		DeviceID:  number("device_id"),
		Since:     moment("since"),
		Before:    moment("before"),
	}
	for _, value := range strings.Split(query.Get("country"), ",") {
		if value = strings.ToUpper(strings.TrimSpace(value)); value != "" {
			filter.Countries = append(filter.Countries, value)
		}
	}
	for _, value := range strings.Split(query.Get("asn"), ",") {
		if number, ok := geoip.ParseASN(value); ok {
			filter.ASNs = append(filter.ASNs, number)
		}
	}
	return filter
}

type accessLogResponse struct {
	Items   []accesslog.Entry `json:"items"`
	Enabled bool              `json:"enabled"`
	// Next continues with older requests, Newest asks for later ones.
	Next   string `json:"next,omitempty"`
	Newest string `json:"newest,omitempty"`
	// Reached is how far a search got that stopped early.
	Reached *time.Time `json:"reached,omitempty"`
}

func (s *Server) handleListAccessLogs(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	filter, limit := accessLogFilter(r), parseIntQuery(r, "limit", 200)
	before, after := r.URL.Query().Get("cursor"), r.URL.Query().Get("after")
	wait := min(time.Duration(max(0, parseIntQuery(r, "wait", 0)))*time.Second, maxLiveWait)
	page, err := s.readAccessLog(r.Context(), filter, before, after, limit, wait)
	if err != nil {
		if r.Context().Err() == nil {
			s.internalError(w, err)
		}
		return
	}
	response := accessLogResponse{Items: append([]accesslog.Entry{}, page.Items...), Enabled: s.accessLog.Enabled(), Next: page.Next, Newest: page.Newest}
	if page.Next != "" && !page.Reached.IsZero() {
		response.Reached = &page.Reached
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

// readAccessLog holds the answer back until there is something new, or the time
// is up.
func (s *Server) readAccessLog(ctx context.Context, filter accesslog.Filter, before, after string, limit int, wait time.Duration) (accesslog.Page, error) {
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	hubStops := s.crowdsecContext().Done()
	for {
		changed := s.accessLog.Changed()
		page, err := s.accessLog.Read(ctx, filter, before, after, limit)
		if err != nil || len(page.Items) > 0 || page.Next != "" || after == "" || wait == 0 {
			return page, err
		}
		after = page.Newest
		select {
		case <-changed:
		case <-timeout.C:
			return page, nil
		case <-hubStops:
			return page, nil
		case <-ctx.Done():
			return page, ctx.Err()
		}
		time.Sleep(liveBreath)
	}
}

func (s *Server) handleExportAccessLogs(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if err := s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "request_log_export", "request_log", nil, map[string]any{}); err != nil {
		s.internalError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), exportTimeout)
	defer cancel()
	_ = stdhttp.NewResponseController(w).SetWriteDeadline(time.Now().Add(exportTimeout))

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="requests-%s.csv"`, time.Now().Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Time (UTC)", "Service", "Method", "Host", "Path", "Status", "Result", "Reason", "Duration (ms)", "Bytes sent", "Bytes received", "Address", "Country", "Operator", "Let in by", "User", "Device", "Key", "Device certificate", "Browser", "Came from", "Request ID"})
	rows := 0
	err := s.accessLog.Each(ctx, accessLogFilter(r), func(entry accesslog.Entry) bool {
		_ = out.Write(exportRow(entry))
		rows++
		if rows%exportFlushEvery == 0 {
			out.Flush()
		}
		return rows < maxExportRows && out.Error() == nil
	})
	out.Flush()
	if err != nil {
		s.logger.Warn("request log: export failed", "error", err)
		panic(stdhttp.ErrAbortHandler)
	}
}

func exportRow(entry accesslog.Entry) []string {
	row := []string{
		entry.Time.UTC().Format(exportTimeFormat), entry.ServiceName, entry.Method, entry.Host, entry.Path, strconv.Itoa(entry.Status), entry.Result(), entry.Reason,
		strconv.FormatInt(entry.LatencyMs, 10), strconv.Itoa(entry.Bytes), strconv.FormatInt(entry.BytesIn, 10), entry.RemoteAddr, entry.Country, entry.Operator,
		entry.Way, entry.UserEmail, entry.Device, entry.KeyName, entry.ClientCert, entry.UserAgent, entry.Referer, entry.RequestID,
	}
	for i, value := range row {
		// Visitors choose these texts, and a spreadsheet would run them as a formula.
		if value != "" && strings.Contains(formulaCharacters, value[:1]) {
			row[i] = "'" + value
		}
	}
	return row
}
