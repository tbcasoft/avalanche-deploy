package main

import (
	"testing"

	"github.com/ava-labs/avalanchego/ids"
	"github.com/ava-labs/avalanchego/utils/constants"
	"github.com/ava-labs/avalanchego/utils/formatting/address"
)

func TestParsePChainOwner(t *testing.T) {
	a := ids.ShortID{1}
	b := ids.ShortID{2}
	fmtAddr := func(chain, hrp string, id ids.ShortID) string {
		s, err := address.Format(chain, hrp, id.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	fujiA := fmtAddr("P", constants.FujiHRP, a)
	fujiB := fmtAddr("P", constants.FujiHRP, b)
	def := ids.ShortID{9}

	t.Run("defaults to wallet address", func(t *testing.T) {
		o, err := parsePChainOwner("x", "", 1, constants.FujiID, def)
		if err != nil || o.Threshold != 1 || len(o.Addresses) != 1 || o.Addresses[0] != def {
			t.Fatalf("got %+v, %v", o, err)
		}
	})
	t.Run("sorts addresses", func(t *testing.T) {
		o, err := parsePChainOwner("x", fujiB+", "+fujiA, 2, constants.FujiID, def)
		if err != nil || o.Threshold != 2 || o.Addresses[0] != a || o.Addresses[1] != b {
			t.Fatalf("got %+v, %v", o, err)
		}
	})
	for name, tc := range map[string]struct {
		addrs     string
		threshold uint
	}{
		"wrong network":      {fmtAddr("P", constants.MainnetHRP, a), 1},
		"wrong chain":        {fmtAddr("X", constants.FujiHRP, a), 1},
		"duplicate":          {fujiA + "," + fujiA, 1},
		"zero threshold":     {fujiA, 0},
		"threshold too high": {fujiA, 2},
		"garbage":            {"not-an-address", 1},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parsePChainOwner("x", tc.addrs, tc.threshold, constants.FujiID, def); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
