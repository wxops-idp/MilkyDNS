package main

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// refusedHeader is what components/callercheck puts on a refusal, so that it is not mistaken for one of the application.
const refusedHeader = "X-Milkydns-Refused"

// protected calls an export as this cluster, which is never on its list, and wants to be refused: only that proves that the caller check is there.
// It returns a condition's reason and message, and whether it is protected.
func protected(ctx context.Context, id Identity, address, gateway, host string) (reason, message string, ok bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+gateway+"/.well-known/milkydns", nil)
	if err != nil {
		return "CannotCheck", err.Error(), false
	}
	req.Host = host
	rsp, err := id.client(address, gateway, 3*time.Second).Do(req)
	if err != nil {
		return "CannotCheck", "cannot call this cluster's own gateway: " + plain(err), false
	}
	defer func() { _ = rsp.Body.Close() }()
	switch {
	case rsp.StatusCode == http.StatusForbidden && rsp.Header.Get(refusedHeader) == "caller-check":
		return "Refuses", "", true
	case rsp.StatusCode == http.StatusNotFound || rsp.StatusCode == http.StatusMisdirectedRequest || rsp.StatusCode >= http.StatusInternalServerError:
		return "NotServed", fmt.Sprintf("Traefik answers %d: it has not taken the route yet, or runs without the caller check, deploy/traefik/callercheck.yaml", rsp.StatusCode), false
	}
	return "Open", fmt.Sprintf("a call that must be refused got through and was answered %d: this service is NOT protected", rsp.StatusCode), false
}
