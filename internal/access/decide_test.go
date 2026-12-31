package access

import (
	"testing"

	"portlyn/internal/domain"
)

const (
	lena = uint(5)
	tom  = uint(6)
	home = uint(2)
	work = uint(3)
)

func person(id uint, providers ...uint) *Person {
	return &Person{User: &domain.User{ID: id, Role: domain.RoleViewer, Active: true}, Providers: providers}
}

// visitor is what somebody brings along.
type visitor struct {
	account     *Person
	device      *Person
	certificate *Certificate
	key         KeyAnswer
	link        bool
	entered     bool
}

func (v visitor) proofs() Proofs {
	of := func(who *Person) func() (Person, bool) {
		return func() (Person, bool) {
			if who == nil {
				return Person{}, false
			}
			return *who, true
		}
	}
	return Proofs{
		Certificate: func() Certificate {
			if v.certificate == nil {
				return Certificate{}
			}
			return *v.certificate
		},
		Key:     func() KeyAnswer { return v.key },
		Link:    func() bool { return v.link },
		Entered: func() bool { return v.entered },
		Account: of(v.account),
		Device:  of(v.device),
	}
}

func service(mode, method string, change ...func(*domain.Service)) domain.Service {
	item := domain.Service{AccessMode: mode, AccessMethod: method, AccessMethodConfig: domain.JSONObject{}, AllowedUsers: domain.JSONUintSlice{lena}, TargetURL: "http://10.0.0.2"}
	for _, apply := range change {
		apply(&item)
	}
	return item
}

func certificate(demand string) func(*domain.Service) {
	return func(item *domain.Service) { item.AccessMethodConfig[domain.ClientCertKey] = demand }
}

func provider(id uint) func(*domain.Service) {
	return func(item *domain.Service) { item.AccessMethodConfig["provider_ids"] = []uint{id} }
}

func terminal(item *domain.Service) { item.TargetURL = "ssh://10.0.0.2" }

func TestDecide(t *testing.T) {
	const (
		public        = domain.AccessModePublic
		authenticated = domain.AccessModeAuthenticated
		restricted    = domain.AccessModeRestricted
		session       = domain.AccessMethodSession
		sso           = domain.AccessMethodOIDCOnly
		pin           = domain.AccessMethodPIN
		code          = domain.AccessMethodEmailCode
		certs         = domain.AccessMethodClientCert
		allow         = domain.AccessRuleAllow
		ask           = domain.AccessRuleAuthenticate
	)
	valid, ofLena, ofMax := &Certificate{Valid: true}, &Certificate{Valid: true, Person: *person(lena)}, &Certificate{Valid: true, Person: *person(tom)}
	noDevices := func(item *domain.Service) { item.DeviceSignInDisabled = true }
	token := person(lena)
	token.User.ViaAPIToken = true
	inactive := person(lena, home)
	inactive.User.Active = false

	for name, tc := range map[string]struct {
		service  domain.Service
		lockdown bool
		rule     string
		visitor  visitor
		way      string
		refusal  Refusal
	}{
		"public":                         {service: service(public, session), way: WayPublic},
		"public, rule asks":              {service: service(public, session), rule: ask, refusal: NeedsSignIn},
		"public, rule asks, account":     {service: service(public, session), rule: ask, visitor: visitor{account: person(tom)}, way: WayAccount},
		"public, rule asks, device":      {service: service(public, session), rule: ask, visitor: visitor{device: person(tom)}, way: WayDevice},
		"public in a lockdown":           {service: service(public, session), lockdown: true, refusal: NeedsSignIn},
		"public in a lockdown, account":  {service: service(public, session), lockdown: true, visitor: visitor{account: person(tom)}, way: WayAccount},
		"nobody":                         {service: service(authenticated, session), refusal: NeedsSignIn},
		"account":                        {service: service(authenticated, session), visitor: visitor{account: person(tom)}, way: WayAccount},
		"device":                         {service: service(authenticated, session), visitor: visitor{device: person(tom)}, way: WayDevice},
		"device not wanted":              {service: service(authenticated, session, noDevices), visitor: visitor{device: person(tom)}, refusal: NeedsSignIn},
		"device in a lockdown":           {service: service(authenticated, session), lockdown: true, visitor: visitor{device: person(tom)}, refusal: NeedsSignIn},
		"account before device":          {service: service(restricted, session), visitor: visitor{account: person(tom), device: person(lena)}, refusal: NotAllowed},
		"key":                            {service: service(restricted, session), visitor: visitor{key: KeyOpens}, way: WayKey},
		"wrong key with an account":      {service: service(authenticated, session), visitor: visitor{key: KeyRefused, account: person(lena)}, refusal: WrongKey},
		"key in a lockdown":              {service: service(authenticated, session), lockdown: true, visitor: visitor{key: KeyOpens}, refusal: NeedsSignIn},
		"wrong key in a lockdown":        {service: service(authenticated, session), lockdown: true, visitor: visitor{key: KeyRefused, account: person(lena)}, way: WayAccount},
		"link":                           {service: service(restricted, session), visitor: visitor{link: true}, way: WayLink},
		"link in a lockdown":             {service: service(restricted, session), lockdown: true, visitor: visitor{link: true}, refusal: NeedsSignIn},
		"rule lets in":                   {service: service(restricted, sso, certificate("required")), rule: allow, way: WayRule},
		"rule in a lockdown":             {service: service(restricted, session), lockdown: true, rule: allow, refusal: NeedsSignIn},
		"named":                          {service: service(restricted, session), visitor: visitor{account: person(lena)}, way: WayAccount},
		"named, by device":               {service: service(restricted, session), visitor: visitor{device: person(lena)}, way: WayDevice},
		"not named":                      {service: service(restricted, session), visitor: visitor{account: person(tom)}, refusal: NotAllowed},
		"not named, by device":           {service: service(restricted, session), visitor: visitor{device: person(tom)}, refusal: NotAllowed},
		"API token of somebody named":    {service: service(restricted, session), visitor: visitor{account: token}, refusal: NotAllowed},
		"provider":                       {service: service(authenticated, sso, provider(home)), visitor: visitor{account: person(lena, home)}, way: WayAccount},
		"another provider":               {service: service(authenticated, sso, provider(home)), visitor: visitor{account: person(lena, work)}, refusal: NeedsSignIn},
		"password instead of a provider": {service: service(authenticated, sso), visitor: visitor{account: person(lena)}, refusal: NeedsSignIn},
		"provider, but turned off":       {service: service(authenticated, sso), visitor: visitor{account: inactive}, refusal: NeedsSignIn},
		"provider, by device":            {service: service(authenticated, sso), visitor: visitor{device: person(lena, home)}, refusal: NeedsSignIn},
		"provider, not named":            {service: service(restricted, sso), visitor: visitor{account: person(tom, home)}, refusal: NotAllowed},
		"provider on a public service":   {service: service(public, sso), refusal: NeedsSignIn},
		"provider in a lockdown":         {service: service(authenticated, sso, provider(home)), lockdown: true, visitor: visitor{account: person(lena, work)}, refusal: NeedsSignIn},
		"PIN":                            {service: service(authenticated, pin), visitor: visitor{entered: true}, way: WayPIN},
		"PIN missing":                    {service: service(authenticated, pin), visitor: visitor{account: person(lena), device: person(lena)}, refusal: NeedsSignIn},
		"PIN where only some get in":     {service: service(restricted, pin), visitor: visitor{entered: true}, refusal: NotAllowed},
		"PIN in a lockdown":              {service: service(authenticated, pin), lockdown: true, visitor: visitor{entered: true}, refusal: NeedsSignIn},
		"code":                           {service: service(authenticated, code), visitor: visitor{entered: true}, way: WayCode},
		"code in a lockdown":             {service: service(authenticated, code), lockdown: true, visitor: visitor{account: person(tom)}, way: WayAccount},
		"certificate only":               {service: service(authenticated, certs), visitor: visitor{certificate: valid}, way: WayCertificate},
		"certificate only, none":         {service: service(authenticated, certs), visitor: visitor{account: person(lena), device: person(lena), key: KeyOpens}, refusal: NeedsCertificate},
		"certificate only, link":         {service: service(authenticated, certs), visitor: visitor{link: true}, way: WayLink},
		"certificate only, named":        {service: service(restricted, certs), visitor: visitor{certificate: ofLena}, way: WayCertificate},
		"certificate only, not named":    {service: service(restricted, certs), visitor: visitor{certificate: ofMax, account: person(lena)}, refusal: NotAllowed},
		"certificate only in a lockdown": {service: service(authenticated, certs), lockdown: true, visitor: visitor{certificate: ofLena}, refusal: NeedsSignIn},
		"both in a lockdown":             {service: service(authenticated, certs), lockdown: true, visitor: visitor{certificate: valid, account: person(tom)}, way: WayAccount},
		"certificate needed":             {service: service(authenticated, session, certificate("required")), visitor: visitor{account: person(lena), device: person(lena), key: KeyOpens, link: true}, refusal: NeedsCertificate},
		"certificate and account":        {service: service(authenticated, session, certificate("required")), visitor: visitor{certificate: valid, account: person(tom)}, way: WayAccount},
		"certificate and device":         {service: service(authenticated, session, certificate("required")), visitor: visitor{certificate: valid, device: person(tom)}, way: WayDevice},
		"certificate and key":            {service: service(authenticated, session, certificate("required")), visitor: visitor{certificate: valid, key: KeyOpens}, way: WayKey},
		"certificate and provider":       {service: service(authenticated, sso, certificate("required")), visitor: visitor{account: person(lena, home)}, refusal: NeedsCertificate},
		"public with a certificate":      {service: service(public, session, certificate("required")), refusal: NeedsCertificate},
		"certificate instead":            {service: service(restricted, sso, certificate("accepted")), visitor: visitor{certificate: ofLena}, way: WayCertificate},
		"certificate of somebody else":   {service: service(restricted, session, certificate("accepted")), visitor: visitor{certificate: ofMax, account: person(lena)}, way: WayAccount},
		"instead, in a lockdown":         {service: service(authenticated, session, certificate("accepted")), lockdown: true, visitor: visitor{certificate: ofLena}, refusal: NeedsSignIn},
		"terminal":                       {service: service(authenticated, session, terminal), visitor: visitor{account: person(tom)}, way: WayAccount},
		"terminal by anything else":      {service: service(public, pin, terminal), rule: allow, visitor: visitor{device: person(lena), certificate: ofLena, key: KeyOpens, link: true, entered: true}, refusal: NeedsSignIn},
		"terminal with a provider":       {service: service(authenticated, sso, terminal, provider(home)), visitor: visitor{account: person(lena, work)}, refusal: NeedsSignIn},
		"terminal, not named":            {service: service(restricted, session, terminal), visitor: visitor{account: person(tom)}, refusal: NotAllowed},
		"a mode nobody knows":            {service: service("someday", session), visitor: visitor{account: person(lena)}, refusal: Unsupported},
	} {
		terms, _ := Of(tc.service)
		if tc.lockdown {
			terms = terms.ForAccounts()
		}
		got := terms.WithRule(tc.rule).Decide(tc.visitor.proofs())
		if got.Way != tc.way || got.Refusal != tc.refusal {
			t.Errorf("%s: %q %q instead of %q %q", name, got.Way, got.Refusal, tc.way, tc.refusal)
		}
	}
}

// Every combination of settings and proofs has to keep these promises.
func TestNoCombinationOpensTooMuch(t *testing.T) {
	people := []*Person{nil, person(tom), person(tom, home), person(lena, work), person(lena, home)}
	var visitors []visitor
	for _, account := range people {
		for _, device := range people[:4] {
			for _, cert := range []*Certificate{nil, {Valid: true}, {Valid: true, Person: *person(lena)}, {Person: *person(lena)}} {
				for _, key := range []KeyAnswer{NoKey, KeyOpens, KeyRefused} {
					for flags := range 4 {
						visitors = append(visitors, visitor{account: account, device: device, certificate: cert, key: key, link: flags&1 > 0, entered: flags&2 > 0})
					}
				}
			}
		}
	}
	named := func(who *Person) bool { return who != nil && who.User.ID == lena }
	for _, mode := range []string{domain.AccessModePublic, domain.AccessModeAuthenticated, domain.AccessModeRestricted} {
		for _, method := range []string{domain.AccessMethodSession, domain.AccessMethodOIDCOnly, domain.AccessMethodPIN, domain.AccessMethodEmailCode, domain.AccessMethodClientCert} {
			for _, demand := range []string{"", domain.ClientCertRequired, domain.ClientCertAccepted} {
				for flags := range 16 {
					item := service(mode, method, provider(home), certificate(demand))
					item.DeviceSignInDisabled = flags&1 > 0
					if flags&2 > 0 {
						terminal(&item)
					}
					lockdown, allow := flags&4 > 0, flags&8 > 0
					terms, _ := Of(item)
					if lockdown {
						terms = terms.ForAccounts()
					}
					if allow {
						terms = terms.WithRule(domain.AccessRuleAllow)
					}
					accountsOnly := lockdown || item.IsTerminal()
					for _, v := range visitors {
						got := terms.Decide(v.proofs())
						if (got.Way == "") == (got.Refusal == "") {
							t.Fatalf("neither in nor out: %+v %+v", item, v)
						}
						valid := v.certificate != nil && v.certificate.Valid
						problem := ""
						switch {
						case !got.Allowed():
						case accountsOnly && got.Way != WayAccount:
							problem = "opened without an account"
						case allow && !accountsOnly:
						case demand == domain.ClientCertRequired && method != domain.AccessMethodClientCert && !valid:
							problem = "opened without the certificate"
						case accountsOnly && method == domain.AccessMethodClientCert && !valid:
							problem = "a lockdown dropped the certificate"
						case got.Way == WayAccount && mode == domain.AccessModeRestricted && !named(v.account):
							problem = "opened for somebody who is not named"
						case got.Way == WayDevice && (item.DeviceSignInDisabled || method != domain.AccessMethodSession || mode == domain.AccessModeRestricted && !named(v.device)):
							problem = "opened for a device"
						case got.Way == WayAccount && method == domain.AccessMethodOIDCOnly && (len(v.account.Providers) == 0 || v.account.Providers[0] != home):
							problem = "opened for another provider"
						case got.Way == WayPublic && (mode != domain.AccessModePublic || method != domain.AccessMethodSession):
							problem = "opened for everybody"
						case got.Way == WayKey && v.key != KeyOpens, got.Way == WayLink && !v.link, got.Way == WayCertificate && !valid, (got.Way == WayPIN || got.Way == WayCode) && !v.entered:
							problem = "opened without the proof"
						}
						if problem != "" {
							t.Fatalf("%s: mode %s, method %s, certificate %q, flags %04b, %+v", problem, mode, method, demand, flags, v)
						}
					}
				}
			}
		}
	}
}

func TestTheGroupWithTheLowestNumberDecides(t *testing.T) {
	item := domain.Service{UseGroupPolicy: true, AllowedUsers: domain.JSONUintSlice{lena}, ServiceGroups: []domain.ServiceGroup{
		{ID: 9, AccessMethod: domain.AccessMethodPIN},
		{ID: 1, Name: "Plain"},
		{ID: 4, Name: "Family", DefaultAccessPolicy: domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{tom}}},
	}}
	terms, group := Of(item)
	if group == nil || group.ID != 4 || !terms.LimitedToPeople() || len(terms.Policy.AllowedUsers) != 2 {
		t.Fatalf("%+v from %+v", terms, group)
	}
	if item.ServiceGroups[0].ID != 9 {
		t.Fatal("the groups of the service were sorted in place")
	}
}
