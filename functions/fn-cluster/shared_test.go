package main

import (
	"bytes"
	"os"
	"testing"
)

func TestSharedCodeIsTheSameInBothFunctions(t *testing.T) {
	here, err := os.ReadFile("shared.go")
	if err != nil {
		t.Fatal(err)
	}
	there, err := os.ReadFile("../fn-fleet/shared.go")
	if err != nil || !bytes.Equal(here, there) {
		t.Error("shared.go differs between fn-cluster and fn-fleet: change both")
	}
}
