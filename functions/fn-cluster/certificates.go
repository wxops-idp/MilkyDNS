package main

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"time"
)

// Authority is a fleet CA that this cluster trusts.
type Authority struct {
	Name        string
	Fingerprint string
	Expires     time.Time
	ExpiresSoon bool
}

// authorities lists the fleet CAs in a PEM bundle: one, or two while the fleet CA is being changed.
func authorities(bundle []byte, now time.Time) []Authority {
	var out []Authority
	for {
		var block *pem.Block
		if block, bundle = pem.Decode(bundle); block == nil {
			return out
		}
		if c, err := x509.ParseCertificate(block.Bytes); err == nil {
			out = append(out, Authority{Name: c.Subject.CommonName, Fingerprint: fingerprint(c), Expires: c.NotAfter, ExpiresSoon: soonOver(c, now, 180*24*time.Hour)})
		}
	}
}

// certificateHealth says whether somebody has to do something about this cluster's certificate, and what.
func certificateHealth(id Identity, problem error, trusted []Authority, now time.Time) condition {
	c := condition{kind: "CertificateHealthy"}
	date := func(t time.Time) string { return t.UTC().Format(time.DateOnly) }
	switch {
	case problem != nil && !id.Expires.IsZero() && now.After(id.Expires):
		c.reason, c.message = "Expired", fmt.Sprintf("it expired on %s: this cluster is cut off until a new one is stored in Secret %s/%s", date(id.Expires), namespace, tlsSecret)
		return c
	case problem != nil:
		c.reason, c.message = "CannotBeUsed", problem.Error()
		return c
	case id.ExpiresSoon:
		c.reason, c.warning = "ExpiresSoon", true
		c.message = fmt.Sprintf("it expires on %s, and was not renewed. It was signed by %q: renew it, or look at why the automation did not", date(id.Expires), id.SignedBy)
		return c
	}
	for _, a := range trusted {
		if a.Fingerprint == id.Root && a.ExpiresSoon {
			c.reason, c.warning = "FleetCAExpiresSoon", true
			c.message = fmt.Sprintf("the fleet CA %q (%s) expires on %s, and every certificate with it: renew it", a.Name, a.Fingerprint, date(a.Expires))
			return c
		}
	}
	c.reason, c.ok = "Healthy", true
	return c
}
