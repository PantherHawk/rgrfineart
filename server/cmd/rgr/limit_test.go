//go:build !devauth

package main

import "testing"

// Deployed builds keep the strict inquiry limit.
func TestInquiryBurstInDeployedBuilds(t *testing.T) {
	if inquiryBurst != 5 {
		t.Fatalf("inquiryBurst = %d, want 5", inquiryBurst)
	}
}
