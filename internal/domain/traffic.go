package domain

const (
	TrafficService = "service"
	TrafficPort    = "port"
	TrafficCountry = "country"

	// TrafficUnknown is the target of requests for an address without a service.
	TrafficUnknown = "0"
	// TrafficAll is the target of the visitors of all services together.
	TrafficAll = "all"
)

// TrafficHour sums up what went to a service, a port or came from a country
// within one hour. For ports, requests are connections.
type TrafficHour struct {
	Hour     int64  `gorm:"primaryKey;autoIncrement:false" json:"hour"`
	Kind     string `gorm:"primaryKey;size:16" json:"-"`
	Target   string `gorm:"primaryKey;size:32" json:"-"`
	Requests int64  `gorm:"not null" json:"requests"`
	Errors   int64  `gorm:"not null" json:"errors"`
	Refused  int64  `gorm:"not null" json:"refused"`
	BytesIn  int64  `gorm:"not null" json:"bytes_in"`
	BytesOut int64  `gorm:"not null" json:"bytes_out"`
}

// TrafficVisitors estimates the visitors of a service on one day. Every start
// of a hub has its own record, so that hubs never overwrite each other. Merged
// they give the visitors of the day, but no address can be read from them.
type TrafficVisitors struct {
	Day    int64  `gorm:"primaryKey;autoIncrement:false"`
	Target string `gorm:"primaryKey;size:32"`
	Hub    string `gorm:"primaryKey;size:32"`
	Sketch []byte `gorm:"not null"`
}
