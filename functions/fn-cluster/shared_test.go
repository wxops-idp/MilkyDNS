package main

import (
	"bytes"
	"os"
	"testing"
)

func TestSharedCodeIsTheSameInEveryFunction(t *testing.T) {
	for file, others := range map[string][]string{"shared.go": {"fn-fleet", "fn-export"}, "traefik.go": {"fn-fleet"}, "identity.go": {"fn-export"}, "authority_test.go": {"fn-export"}} {
		here, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, other := range others {
			if there, err := os.ReadFile("../" + other + "/" + file); err != nil || !bytes.Equal(here, there) {
				t.Errorf("%s differs between fn-cluster and %s: change both", file, other)
			}
		}
	}
}
