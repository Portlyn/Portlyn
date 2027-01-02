package access

import (
	"portlyn/internal/domain"
)

// The ways into a service. The request log names them.
const (
	WayPublic      = "public"
	WayRule        = "rule"
	WayCertificate = "certificate"
	WayKey         = "key"
	WayLink        = "link"
	WayPIN         = "pin"
	WayCode        = "email_code"
	WayAccount     = "account"
	WayDevice      = "device"
)

// Refusal says what is missing.
type Refusal string

const (
	NeedsCertificate Refusal = "certificate"
	NeedsSignIn      Refusal = "sign_in"
	WrongKey         Refusal = "wrong_key"
	NotAllowed       Refusal = "not_allowed"
	Unsupported      Refusal = "unsupported"
)

// Person is somebody with an account.
type Person struct {
	User     *domain.User
	GroupIDs []uint
	// Providers are those the person signed in with.
	Providers []uint
}

// Certificate is that of the connection. The person is empty when the
// certificate belongs to nobody.
type Certificate struct {
	Valid  bool
	Person Person
}

type KeyAnswer int

const (
	NoKey KeyAnswer = iota
	KeyOpens
	// KeyRefused is final, whoever sent the key has to hear that it is wrong.
	KeyRefused
)

// Proofs are what a visitor brings along. Each one is only looked at when it
// matters, one that is missing counts as not there.
type Proofs struct {
	Certificate func() Certificate
	Key         func() KeyAnswer
	Link        func() bool
	// Entered tells whether the PIN or the code was entered.
	Entered func() bool
	Account func() (Person, bool)
	// Device returns the person a device in the tunnel belongs to.
	Device func() (Person, bool)
}

type Decision struct {
	// Way is empty when the visitor does not get in.
	Way     string
	Refusal Refusal
	Person  Person
}

func (d Decision) Allowed() bool { return d.Way != "" }

func refused(why Refusal) Decision { return Decision{Refusal: why} }

// Decide goes through the ways in one after the other: a rule, the certificate,
// a key, a shared link and at last the sign-in.
func (t Terms) Decide(p Proofs) Decision {
	if t.SkipsSignIn {
		return Decision{Way: WayRule}
	}
	link := func() bool { return !t.AccountsOnly && p.Link != nil && p.Link() }

	if demand := t.CertificateDemand(); demand != "" {
		var certificate Certificate
		if p.Certificate != nil {
			certificate = p.Certificate()
		}
		opened := t.limited(WayCertificate, certificate.Person)
		switch {
		case certificate.Valid && demand == domain.ClientCertOnly, certificate.Valid && demand == domain.ClientCertAccepted && opened.Allowed():
			return opened
		case certificate.Valid, demand == domain.ClientCertAccepted:
		case demand == domain.ClientCertOnly && link():
			return Decision{Way: WayLink}
		default:
			return refused(NeedsCertificate)
		}
	}

	if !t.AccountsOnly && t.AsksToSignIn() && p.Key != nil {
		switch p.Key() {
		case KeyOpens:
			return Decision{Way: WayKey}
		case KeyRefused:
			return refused(WrongKey)
		}
	}
	if link() {
		return Decision{Way: WayLink}
	}
	return t.signIn(p)
}

func (t Terms) signIn(p Proofs) Decision {
	switch t.Policy.AccessMode {
	case "", domain.AccessModePublic, domain.AccessModeAuthenticated, domain.AccessModeRestricted:
	default:
		return refused(Unsupported)
	}
	switch t.Method {
	case domain.AccessMethodPIN, domain.AccessMethodEmailCode:
		if p.Entered == nil || !p.Entered() {
			return refused(NeedsSignIn)
		}
		// The names of these methods are also those of the ways.
		return t.limited(t.Method, Person{})
	case domain.AccessMethodOIDCOnly:
		person, ok := ask(p.Account)
		if !ok || !person.User.Active || !domain.ProviderAccepted(t.Config, person.Providers...) {
			return refused(NeedsSignIn)
		}
		return t.limited(WayAccount, person)
	case domain.AccessMethodSession:
	default:
		return refused(Unsupported)
	}
	if t.public() {
		return Decision{Way: WayPublic}
	}
	if person, ok := ask(p.Account); ok {
		return t.limited(WayAccount, person)
	}
	if t.DeviceSignIn && !t.AccountsOnly {
		if person, ok := ask(p.Device); ok {
			return t.limited(WayDevice, person)
		}
	}
	return refused(NeedsSignIn)
}

func ask(proof func() (Person, bool)) (Person, bool) {
	if proof == nil {
		return Person{}, false
	}
	person, ok := proof()
	return person, ok && person.User != nil
}

// limited keeps out who is not named where only some people get in.
func (t Terms) limited(way string, person Person) Decision {
	if t.Policy.AccessMode == domain.AccessModeRestricted && t.Policy.AccessThrough(person.User, person.GroupIDs) == "" {
		return Decision{Refusal: NotAllowed, Person: person}
	}
	return Decision{Way: way, Person: person}
}

// ProvidersOf is how somebody signed in this time. An API token has no session,
// so it never counts as single sign-on.
func ProvidersOf(session *domain.Session) []uint {
	if session == nil || session.ProviderID == nil {
		return nil
	}
	return []uint{*session.ProviderID}
}
