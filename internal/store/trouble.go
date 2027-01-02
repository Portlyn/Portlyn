package store

import (
	"database/sql/driver"
	"errors"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	TroubleFull     = "the disk of the database is full"
	TroubleReadOnly = "the database cannot be written to"
	TroubleAway     = "the database does not answer"
)

// Trouble names a problem of the database itself. It is empty for everything else.
func Trouble(err error) string {
	if err == nil {
		return ""
	}
	var refused *pgconn.PgError
	if errors.As(err, &refused) {
		switch {
		case refused.Code == "53100":
			return TroubleFull
		case refused.Code == "25006":
			return TroubleReadOnly
		case strings.HasPrefix(refused.Code, "57P") || strings.HasPrefix(refused.Code, "08") || refused.Code == "53300":
			return TroubleAway
		}
		return ""
	}
	var connecting *pgconn.ConnectError
	var network *net.OpError
	if errors.As(err, &connecting) || errors.As(err, &network) || errors.Is(err, driver.ErrBadConn) {
		return TroubleAway
	}
	var file interface{ Code() int }
	if errors.As(err, &file) {
		switch file.Code() & 0xff {
		case 13:
			return TroubleFull
		case 8:
			return TroubleReadOnly
		case 10, 14:
			return TroubleAway
		}
	}
	return ""
}
