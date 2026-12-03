package web

import "testing"

func TestAlsoLoopback(t *testing.T) {
	for host, want := range map[string]bool{"192.168.1.20": true, "10.0.0.5": true, "127.0.0.1": false, "0.0.0.0": false, "::": false, "localhost": false, "": false} {
		if got := alsoLoopback(host); got != want {
			t.Errorf("alsoLoopback(%q) = %v, want %v", host, got, want)
		}
	}
}
