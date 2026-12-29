// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"maps"
	"slices"
	"strings"
)

// builtinKeys are the key lists of OneDroid's own witnesses, by host, as published on 25 Dec 2026 (seq 4 each). The
// production list is also in github.com/OneDro1d/onedroid-witness, trust/. A later list counts when the key in use here
// signed it (ReadKeyList).
var builtinKeys = map[string]*KeyList{
	"evidence.onedroid.ai": {Witness: "witness:onedroid", Seq: 4, Keys: []TrustedKey{
		builtin("witness:onedroid:2026a", "FGQJR9+XCXZWa5StLjHj3XDEBsUHAdX4wHVQepaisMM=", "2026-11-27T22:53:47Z", "2026-11-28T17:03:56Z", ""),
		builtin("witness:onedroid:20261128-1", "irJCX3FD8/F/dMmcOyO74F1lbhW0pmh1ZMPqlqSIXRM=", "2026-11-28T17:03:56Z", "2026-11-30T15:35:28Z", ""),
		builtin("witness:onedroid:20261130-1", "nBaOnMPHqvE3c4EotAO/1+DVN5rqpjbOjd3ZYrodSuc=", "2026-11-30T15:35:28Z", "2026-12-04T14:54:57Z", ""),
		builtin("witness:onedroid:20261204-1", "cHFH1q+LqsBxBJGqptAFvncmuEdAcgl8K6XIw5sWAaQ=", "2026-12-04T14:54:57Z", "", ""),
	}},
	"evidence-dev.onedroid.ai": {Witness: "witness:onedroid-dev", Seq: 4, Keys: []TrustedKey{
		builtin("witness:onedroid-dev:2026a", "dxErALTrcTWh00Vx0Q78ca8f3KSyqdhQslyf1axDNXs=", "2026-11-24T19:37:02Z", "2026-11-28T15:56:59Z", "2026-11-28T15:56:59Z"),
		builtin("witness:onedroid-dev:20261128-1", "sbzHAHJFL46Xlwyj1bJku1KZjJ6A9fruE8Fb9hbycxY=", "2026-11-28T15:56:59Z", "2026-11-30T15:31:24Z", ""),
		builtin("witness:onedroid-dev:20261130-1", "YKjWBn5oD898ZmbJtlsq20I4ZML/Y5pJ2mjGv3eeCjU=", "2026-11-30T15:31:24Z", "2026-12-21T16:27:46Z", ""),
		builtin("witness:onedroid-dev:20261221-1", "GblfjBvJYcs+j0n2a39Ly6J9foSobwmyEntGJbS1RYU=", "2026-12-21T16:27:46Z", "", ""),
	}},
}

func builtin(id, public, from, to, revoked string) TrustedKey {
	k := TrustedKey{ID: id, Alg: "ed25519", Public: public, ValidFrom: from}
	if to != "" {
		k.ValidTo = &to
	}
	if revoked != "" {
		k.RevokedAt = &revoked
	}
	return k
}

// BuiltinHosts are the hosts of OneDroid's own witnesses.
func BuiltinHosts() []string { return slices.Sorted(maps.Keys(builtinKeys)) }

// IsBuiltinWitness says whether name is what one of OneDroid's own witnesses calls itself.
func IsBuiltinWitness(name string) bool {
	for _, l := range builtinKeys {
		if l.Witness == name {
			return true
		}
	}
	return false
}

// BuiltinKeys is the key list this kit holds for the witness at rawURL: OneDroid's own witnesses over https, else nil.
func BuiltinKeys(rawURL string) *KeyList {
	u, err := checkURL(rawURL)
	if err != nil || u.Scheme != "https" || u.Port() != "" && u.Port() != "443" {
		return nil
	}
	return builtinKeys[strings.ToLower(u.Hostname())]
}
