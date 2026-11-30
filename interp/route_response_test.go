package interp

import "testing"

// TestMapRouteResponseAuthVariants pins D-RESP's AuthError mapping case by
// case. The identity enum carries a distinction the status must preserve:
//
//   - denied and expired both mean "authenticate again" (401);
//   - csrf is an authenticated request that may not perform the action (403);
//   - locked, missing, and unavailable stay coarse 500 so the response is not
//     an account-existence or verifier-state oracle.
//
// The test enumerates every documented AuthError case in syntax/base.go. A new
// case must be added here with a deliberate status, not fall through silently.
func TestMapRouteResponseAuthVariants(t *testing.T) {
	cases := []struct {
		authCase   string
		wantStatus int
		wantError  string
	}{
		{"denied", RouteStatusUnauthorized, "AuthError.denied"},
		{"expired", RouteStatusUnauthorized, "AuthError.expired"},
		{"csrf", RouteStatusForbidden, "AuthError.csrf"},
		{"locked", RouteStatusInternal, "internal"},
		{"missing", RouteStatusInternal, "internal"},
		{"unavailable", RouteStatusInternal, "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.authCase, func(t *testing.T) {
			v := EnumValue{
				Type: baseResultType,
				Case: "err",
				Payload: EnumValue{
					Type: "AuthError",
					Case: tc.authCase,
				},
			}
			resp := MapRouteResponse(v)
			if resp.Status != tc.wantStatus {
				t.Fatalf("AuthError.%s status = %d, want %d", tc.authCase, resp.Status, tc.wantStatus)
			}
			if resp.Error != tc.wantError {
				t.Fatalf("AuthError.%s error = %q, want %q", tc.authCase, resp.Error, tc.wantError)
			}
		})
	}
}

// TestMapRouteResponseNonAuth pins the rest of D-RESP: ok carries the value,
// a missing lookup is 404, and a non-Result body is a successful 200.
func TestMapRouteResponseNonAuth(t *testing.T) {
	ok := MapRouteResponse(EnumValue{
		Type:    baseResultType,
		Case:    "ok",
		Payload: IntValue(7),
	})
	if ok.Status != RouteStatusOK || ok.Value != IntValue(7) {
		t.Fatalf("ok = %+v, want 200 with the payload", ok)
	}

	missing := MapRouteResponse(EnumValue{
		Type: baseResultType,
		Case: "err",
		Payload: EnumValue{
			Type: baseLookupErrorType,
			Case: "missing",
		},
	})
	if missing.Status != RouteStatusNotFound || missing.Error != "LookupError.missing" {
		t.Fatalf("missing = %+v, want 404 LookupError.missing", missing)
	}

	bare := MapRouteResponse(IntValue(3))
	if bare.Status != RouteStatusOK || bare.Value != IntValue(3) {
		t.Fatalf("bare body = %+v, want 200 with the value", bare)
	}
}
