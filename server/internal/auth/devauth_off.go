//go:build !devauth

package auth

// DevVerifier is nil in every build except UAT's: production has no fake provider.
func DevVerifier() Verifier { return nil }
