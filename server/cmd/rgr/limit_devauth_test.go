//go:build devauth

package main

import "testing"

// Every UAT browser shares one address, so test builds need a higher limit.
func TestInquiryBurstInTestBuilds(t *testing.T) {
	if inquiryBurst < 50 {
		t.Fatalf("inquiryBurst = %d, want at least 50", inquiryBurst)
	}
}
