package main

import (
	"strings"
	"testing"
	"time"

	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
)

func TestSaysWhatToDoAboutTheCertificate(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(*testing.T, *scene)
		reason  string
		message string
		ready   bool
	}{
		"nothing": {func(*testing.T, *scene) {}, "Healthy", "", true},
		"it expires soon, but still works": {func(t *testing.T, s *scene) {
			*s = signedAgain(t, time.Hour+20*time.Minute, year)
		}, "ExpiresSoon", `signed by "fleet"`, true},
		"the fleet CA expires soon": {func(t *testing.T, s *scene) {
			*s = signedAgain(t, 4*time.Hour, 75*time.Minute)
		}, "FleetCAExpiresSoon", "every certificate with it", true},
		"it has expired": {func(t *testing.T, s *scene) {
			*s = signedAgain(t, 30*time.Minute, year)
		}, "Expired", "cut off until a new one is stored in Secret milkydns-system/milkydns-cluster-tls", false},
		"another CA signed it": {func(t *testing.T, s *scene) { s.crt, s.key = newAuthority(t).sign(gpuID, year) }, "CannotBeUsed", "did not sign", false},
		"there is none":        {func(_ *testing.T, s *scene) { s.crt = nil }, "Missing", "none yet", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := member(t, fromFleet(t))
			tc.change(t, &s)
			s.observed = map[string]string{}
			for n := range s.run(t).GetDesired().GetResources() {
				s.observed[n] = ready
			}
			rsp := s.run(t)
			status := no
			if tc.reason == "Healthy" {
				status = yes
			}
			if msg := is(t, rsp, "CertificateHealthy", tc.reason, status); !strings.Contains(msg, tc.message) {
				t.Errorf("message = %q, want %q", msg, tc.message)
			}
			if got := rsp.GetDesired().GetComposite().GetReady() == fnv1.Ready_READY_TRUE; got != tc.ready {
				t.Errorf("ready = %v: a warning is not a failure", got)
			}
		})
	}
}

// signedAgain is a member whose certificate and fleet CA have other lives, both counted from an hour ago.
func signedAgain(t *testing.T, life, caLife time.Duration) scene {
	t.Helper()
	ca := newAuthorityFor(t, caLife)
	crt, key := ca.sign(gpuID, life)
	return scene{xr: xcluster, crt: crt, key: key, ca: ca.pem, port: ca.gateway(serve(fromFleet(t)), "fleet.wxops.internal")}
}

func TestShowsWhoSignedAndWhichFleetCAsAreTrusted(t *testing.T) {
	s := member(t, fromFleet(t))
	s.ca = append(append([]byte{}, newAuthority(t).pem...), s.ca...) // both, while the fleet CA is being replaced
	st := statusOf(s.run(t))
	trusted, _ := st["fleetCAs"].([]any)
	if len(trusted) != 2 {
		t.Fatalf("fleetCAs = %v", trusted)
	}
	if at(st, "certificate", "signedBy") != "fleet" || at(st, "certificate", "fleetCA") != at(trusted[1], "fingerprint") || at(trusted[0], "fingerprint") == at(trusted[1], "fingerprint") {
		t.Errorf("certificate = %v, trusted = %v", st["certificate"], trusted)
	}
}

func TestARenewedFleetCAKeepsEveryCertificateValid(t *testing.T) {
	old := newAuthorityFor(t, 75*time.Minute) // expires soon
	crt, key := old.sign(gpuID, year)
	renewed := authorityWith(t, old.key, year)
	for name, bundle := range map[string][]byte{"only the renewed one": renewed.pem, "both": append(append([]byte{}, old.pem...), renewed.pem...)} {
		id, err := NewIdentity("gpu", crt, key, bundle, now)
		if err != nil || id.Root != fingerprint(renewed.cert) {
			t.Errorf("%s: %v, root %s", name, err, id.Root)
		}
		if c := certificateHealth(id, err, authorities(bundle, now), now); !c.ok {
			t.Errorf("%s: %s %s", name, c.reason, c.message)
		}
	}
}
