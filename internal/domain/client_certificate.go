package domain

import "time"

// AccessMethodClientCert opens a service to devices with a certificate, nobody
// signs in. A hub that does not know it yet asks for a sign-in instead.
const AccessMethodClientCert = "client_cert"

// ClientCertKey is where the access method config says what a certificate means
// for a service that also asks people to sign in.
const ClientCertKey = "client_cert"

const (
	ClientCertOnly     = "only"
	ClientCertRequired = "required"
	ClientCertAccepted = "accepted"
)

// ClientCertDemand tells what a certificate means for a service, or nothing. A
// value from a newer hub counts as required.
func ClientCertDemand(method string, config JSONObject) string {
	if method == AccessMethodClientCert {
		return ClientCertOnly
	}
	switch value, _ := config[ClientCertKey].(string); value {
	case "", ClientCertAccepted:
		return value
	default:
		return ClientCertRequired
	}
}

// ClientAuthority signs the certificates of devices. Without a key it only tells
// which certificates from elsewhere are good.
type ClientAuthority struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	Name           string    `gorm:"size:255;not null" json:"name"`
	CertificatePEM string    `gorm:"type:text;not null" json:"certificate_pem"`
	KeyEncrypted   string    `gorm:"type:text;not null;default:''" json:"-"`
	Uploaded       bool      `gorm:"not null;default:false" json:"uploaded"`
	ExpiresAt      time.Time `gorm:"not null" json:"expires_at"`
	CreatedAt      time.Time `json:"created_at"`
}

// ClientCertificate is the certificate of a device. With a user it stands for
// that person.
type ClientCertificate struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	Name        string     `gorm:"size:255;not null" json:"name"`
	AuthorityID uint       `gorm:"index;not null" json:"authority_id"`
	Fingerprint string     `gorm:"size:64;not null" json:"fingerprint"`
	Identity    string     `gorm:"uniqueIndex;size:64;not null" json:"-"`
	UserID      *uint      `gorm:"index" json:"user_id"`
	ExpiresAt   time.Time  `gorm:"not null" json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
	// The file stays for a while, so that a phone can fetch it. It is locked with a
	// password that is not kept.
	FileEncrypted string     `gorm:"type:text;not null;default:''" json:"-"`
	FileTokenHash string     `gorm:"index;size:64;not null;default:''" json:"-"`
	FileUntil     *time.Time `json:"-"`
	CreatedAt     time.Time  `json:"created_at"`
}
