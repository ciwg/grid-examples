package main

import "testing"

func TestReplayConfigRequiresAllInputs(t *testing.T) {
	t.Parallel()
	if err := (replayConfig{}).validate(); err == nil {
		t.Fatal("empty replay config unexpectedly validated")
	}
	config := replayConfig{
		dataRoot:               "data",
		endpoint:               "127.0.0.1:7026",
		certificateBase64:      "Y2VydGlmaWNhdGU=",
		certificateFingerprint: "fingerprint",
		rawBase64:              "ZW52ZWxvcGU=",
	}
	if err := config.validate(); err != nil {
		t.Fatalf("complete replay config: %v", err)
	}
}
