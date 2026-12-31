package http

import (
	"cmp"
	"context"
	stdhttp "net/http"
	"slices"
	"strconv"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/traffic"
)

const trafficListLength = 10

type trafficTarget struct {
	ID       uint   `json:"id,omitempty"`
	Name     string `json:"name"`
	Requests int64  `json:"requests"`
	Errors   int64  `json:"errors"`
	Refused  int64  `json:"refused"`
	Bytes    int64  `json:"bytes"`
}

type trafficMonth struct {
	Since   time.Time `json:"since"`
	Bytes   int64     `json:"bytes"`
	LimitGB int       `json:"limit_gb"`
}

type trafficResponse struct {
	Since time.Time            `json:"since"`
	Hours []domain.TrafficHour `json:"hours"`
	// DailyVisitors is the average of the complete days, or today when there is
	// none.
	DailyVisitors int64           `json:"daily_visitors"`
	Services      []trafficTarget `json:"services,omitempty"`
	Ports         []trafficTarget `json:"ports,omitempty"`
	Countries     []trafficTarget `json:"countries,omitempty"`
	Month         *trafficMonth   `json:"month,omitempty"`
}

// trafficSince reads where a period begins. The browser knows when a day
// begins for its user.
func trafficSince(r *stdhttp.Request) time.Time {
	now := time.Now().UTC()
	oldest := now.Add(-traffic.Keep)
	since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
	switch {
	case err != nil || since.After(now):
		return now.Add(-23 * time.Hour).Truncate(time.Hour)
	case since.Before(oldest):
		return oldest.Truncate(time.Hour)
	default:
		return since.UTC().Truncate(time.Hour)
	}
}

func (s *Server) handleTraffic(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	response := trafficResponse{Since: trafficSince(r)}
	target, visitors := r.URL.Query().Get("service_id"), domain.TrafficAll
	if target != "" {
		id, err := strconv.ParseUint(target, 10, strconv.IntSize)
		if err != nil {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "service_id must be a number")
			return
		}
		target = strconv.FormatUint(id, 10)
		visitors = target
	}
	var err error
	if response.Hours, err = s.traffic.Hours(r.Context(), target, response.Since); err != nil {
		s.internalError(w, err)
		return
	}
	if response.DailyVisitors, err = s.dailyVisitors(r.Context(), visitors, response.Since); err != nil {
		s.internalError(w, err)
		return
	}
	if target == "" {
		if err := s.addTrafficLists(r.Context(), &response); err != nil {
			s.internalError(w, err)
			return
		}
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) dailyVisitors(ctx context.Context, target string, since time.Time) (int64, error) {
	rows, err := s.traffic.Visitors(ctx, target, since)
	if err != nil {
		return 0, err
	}
	days := map[int64]*traffic.Sketch{}
	for _, row := range rows {
		if days[row.Day] == nil {
			days[row.Day] = &traffic.Sketch{}
		}
		days[row.Day].Merge(traffic.ParseSketch(row.Sketch))
	}
	today := time.Now().Unix() / 86400
	first := (since.Unix() + 86399) / 86400
	var sum, complete int64
	for day, sketch := range days {
		if day >= first && day < today {
			sum += sketch.Count()
			complete++
		}
	}
	if complete > 0 {
		return (sum + complete/2) / complete, nil
	}
	if days[today] == nil {
		return 0, nil
	}
	return days[today].Count(), nil
}

func (s *Server) addTrafficLists(ctx context.Context, response *trafficResponse) error {
	sums, err := s.traffic.Targets(ctx, response.Since)
	if err != nil {
		return err
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return err
	}
	ports, err := s.portForwards.List(ctx)
	if err != nil {
		return err
	}
	names := map[string]map[string]string{domain.TrafficService: {}, domain.TrafficPort: {}}
	for _, item := range services {
		names[domain.TrafficService][strconv.FormatUint(uint64(item.ID), 10)] = item.Name
	}
	for _, item := range ports {
		names[domain.TrafficPort][strconv.FormatUint(uint64(item.ID), 10)] = item.Name
	}
	for _, sum := range sums {
		item := trafficTarget{Name: sum.Target, Requests: sum.Requests, Errors: sum.Errors, Refused: sum.Refused, Bytes: sum.BytesIn + sum.BytesOut}
		if sum.Kind == domain.TrafficCountry {
			response.Countries = append(response.Countries, item)
			continue
		}
		id, _ := strconv.ParseUint(sum.Target, 10, strconv.IntSize)
		name, known := names[sum.Kind][sum.Target]
		if !known {
			continue
		}
		item.ID, item.Name = uint(id), name
		if sum.Kind == domain.TrafficPort {
			response.Ports = append(response.Ports, item)
		} else {
			response.Services = append(response.Services, item)
		}
	}
	response.Services, response.Countries = busiest(response.Services), busiest(response.Countries)
	response.Ports = busiest(response.Ports)

	settings, err := s.appSettings.Get(ctx)
	if err != nil {
		return err
	}
	month := trafficMonth{Since: monthStart(time.Now()), LimitGB: settings.TrafficLimitGB}
	if month.Bytes, err = s.traffic.Volume(ctx, month.Since); err != nil {
		return err
	}
	response.Month = &month
	return nil
}

func busiest(items []trafficTarget) []trafficTarget {
	slices.SortFunc(items, func(a, b trafficTarget) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name))
	})
	return items[:min(len(items), trafficListLength)]
}

func monthStart(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}

type refusedAddress struct {
	accesslog.RefusedAddress
	ServiceName string `json:"service_name,omitempty"`
	Blocked     bool   `json:"blocked"`
	InTunnel    bool   `json:"in_tunnel"`
}

// handleTrafficRefused names addresses, so it only reaches back as far as the
// request log does.
func (s *Server) handleTrafficRefused(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	found, err := s.accessLog.Refused(r.Context(), trafficSince(r))
	if err != nil {
		s.internalError(w, err)
		return
	}
	services, err := s.services.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	lists, err := s.blockLists(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	tunnel, err := s.tunnelNetwork(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	items := make([]refusedAddress, 0, len(found))
	for _, address := range found {
		item := refusedAddress{RefusedAddress: address, Blocked: lists.contain(address.Address)}
		if network, ok := limits.ParsePrefix(address.Address); ok && tunnel.IsValid() {
			item.InTunnel = network.Overlaps(tunnel)
		}
		if at := slices.IndexFunc(services, func(service domain.Service) bool { return service.ID == address.ServiceID }); at >= 0 {
			item.ServiceName = services[at].Name
		}
		items = append(items, item)
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"items": items, "enabled": s.accessLog.Enabled()})
}
