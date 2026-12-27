// SPDX-License-Identifier: Apache-2.0

package claimcheck

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/OneDro1d/onedroid-indie/internal/egress"
)

// ---------- is it the witness's answer, and is it about this claim? ----------
//
// An answer counts only when a key this kit trusts for the witness signed it, and what was signed is about the claim and
// the evidence that were sent (onedroid-witness, SPEC §6 steps 1, 2, 3 and 5). The seal is not read here: `witness-verify`
// checks it. The price, the replayed mark and the names of failing tests stand outside the signature.

const (
	statementType  = "application/vnd.in-toto+json"
	claimPredicate = "https://onedroid.ai/witness/claim/v1"
	listPredicate  = "https://onedroid.ai/witness/key-list/v1"
	maxKeyList     = 1 << 20
)

// TrustedKey is one key of a witness's key list.
type TrustedKey struct {
	ID        string  `json:"key_id"`
	Alg       string  `json:"alg"`
	Public    string  `json:"public"` // base64 of the 32 bytes
	ValidFrom string  `json:"valid_from"`
	ValidTo   *string `json:"valid_to"`
	RevokedAt *string `json:"revoked_at"`
}

// KeyList is a witness's id and the keys it signs with, old ones included.
type KeyList struct {
	Witness string       `json:"witness"`
	Seq     int          `json:"seq"`
	Keys    []TrustedKey `json:"keys"`
}

// ErrNoKeys: no key of this witness is known here, so no answer of it could be checked.
var ErrNoKeys = errors.New("no signing key of this claim witness is known here, so its answers cannot be checked and nothing was sent")

// errUnknownKey: the record names a key the list does not hold: the list is out of date, or the record is not the witness's.
var errUnknownKey = errors.New("the claim witness's answer is signed with a key that is not in its key list")

func notWitnessed(format string, a ...any) error {
	return fmt.Errorf("the claim witness's answer was not taken: "+format, a...)
}

func (l *KeyList) key(id string) (TrustedKey, bool) {
	for _, k := range l.Keys {
		if k.ID == id {
			return k, true
		}
	}
	return TrustedKey{}, false
}

// envelope is a DSSE envelope.
type envelope struct {
	PayloadType string `json:"payloadType"`
	Payload     string `json:"payload"`
	Signatures  []struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	} `json:"signatures"`
}

// open checks the envelope's signature by a key of the list and returns the payload that was signed.
func (l *KeyList) open(raw json.RawMessage) (payload []byte, by TrustedKey, err error) {
	var e envelope
	if json.Unmarshal(raw, &e) != nil || e.PayloadType != statementType {
		return nil, by, notWitnessed("it is not a signed in-toto statement")
	}
	if payload, err = base64.StdEncoding.Strict().DecodeString(e.Payload); err != nil {
		return nil, by, notWitnessed("its payload is not base64")
	}
	if len(e.Signatures) == 0 {
		return nil, by, notWitnessed("it is not signed")
	}
	msg := append([]byte(fmt.Sprintf("DSSEv1 %d %s %d ", len(e.PayloadType), e.PayloadType, len(payload))), payload...)
	known := false
	for _, s := range e.Signatures {
		k, ok := l.key(s.KeyID)
		if !ok {
			continue
		}
		known = true
		pub, perr := base64.StdEncoding.DecodeString(k.Public)
		sig, serr := base64.StdEncoding.Strict().DecodeString(s.Sig)
		if perr == nil && serr == nil && len(pub) == ed25519.PublicKeySize && k.Alg == "ed25519" && ed25519.Verify(pub, msg, sig) {
			return payload, k, nil
		}
	}
	if !known {
		return nil, by, errUnknownKey
	}
	return nil, by, notWitnessed("its signature does not verify")
}

// statement is the part of a signed claim record the check reads, with every number kept as written.
type statement struct {
	PredicateType string `json:"predicateType"`
	Subject       []struct {
		Digest struct {
			SHA256 string `json:"sha256"`
		} `json:"digest"`
	} `json:"subject"`
	Predicate map[string]any `json:"predicate"`
}

func decodeNumbers(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(v)
}

func canonicalSum(prefix, salt []byte, v any) string {
	c, err := Canonical(v)
	if err != nil {
		return ""
	}
	h := sha256.New()
	h.Write(prefix)
	h.Write(salt)
	h.Write(c)
	return hex.EncodeToString(h.Sum(nil))
}

func field(m map[string]any, path ...string) any {
	var v any = m
	for _, p := range path {
		o, _ := v.(map[string]any)
		v = o[p]
	}
	return v
}

func text(m map[string]any, path ...string) string {
	s, _ := field(m, path...).(string)
	return s
}

// VerifyAnswer checks that answer (record_id, envelope, disclosure) is signed by a key of l that was good at its time, and
// that what was signed is the answer to cl: the same five fields, and the same evidence.
func (l *KeyList) VerifyAnswer(answer json.RawMessage, cl Claim) error {
	var a struct {
		Envelope   json.RawMessage `json:"envelope"`
		Disclosure json.RawMessage `json:"disclosure"`
	}
	if err := json.Unmarshal(answer, &a); err != nil || len(a.Envelope) == 0 {
		return notWitnessed("it holds no signed record")
	}
	payload, key, err := l.open(a.Envelope)
	if err != nil {
		return err
	}
	var st statement
	if decodeNumbers(payload, &st) != nil || st.PredicateType != claimPredicate || len(st.Subject) != 1 {
		return notWitnessed("the signed record is not about a claim")
	}
	p := st.Predicate
	if id := text(p, "witness", "id"); id != l.Witness {
		return notWitnessed("the signed record is of the witness %q, not %q", cut(id, 80), l.Witness)
	}
	if id := text(p, "witness", "key_id"); id != key.ID {
		return notWitnessed("the signed record names the key %q, and %q signed it", cut(id, 80), key.ID)
	}
	if err := key.goodAt(text(p, "witnessed_at")); err != nil {
		return err
	}
	// what was judged: in the record itself when it is public, else in the disclosure the record commits to
	view, subject := p, st.Subject[0].Digest.SHA256
	if text(p, "visibility") == "public" {
		if subject != canonicalSum(nil, nil, p["claim"]) {
			return notWitnessed("the signed record's id is not its claim's")
		}
	} else {
		var d struct {
			Salt string         `json:"salt"`
			Body map[string]any `json:"body"`
		}
		if decodeNumbers(a.Disclosure, &d) != nil {
			return notWitnessed("it does not disclose the claim it judged")
		}
		salt, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(d.Salt, "="))
		if err != nil || len(salt) == 0 {
			return notWitnessed("it does not disclose the claim it judged")
		}
		if subject != canonicalSum([]byte("witness-commit/1|claim|"), salt, d.Body["claim"]) ||
			text(p, "body_commitment") != canonicalSum([]byte("witness-commit/1|body|"), salt, d.Body) {
			return notWitnessed("the claim and evidence it discloses are not the ones that were signed")
		}
		view = d.Body
	}
	sent, err := wireClaim(cl)
	if err != nil {
		return err
	}
	want, _ := Canonical(sent)
	if got, err := Canonical(view["claim"]); err != nil || !bytes.Equal(got, want) {
		return notWitnessed("the signed record is about another claim than the one sent")
	}
	if got, want := signedEvidence(view["evidence"]), sentEvidence(cl.Evidence); got != want {
		return notWitnessed("the signed record is about other evidence than what was sent")
	}
	return nil
}

// ReadAnswer is an answer kept earlier ({record_id, envelope, disclosure}), read after the same check.
func (l *KeyList) ReadAnswer(kept json.RawMessage, cl Claim) (Result, error) {
	if err := l.VerifyAnswer(kept, cl); err != nil {
		return Result{}, err
	}
	return decodeAnswer(kept)
}

// goodAt says whether the key was in use when the record was signed. The time is the witness's own word; an unsealed
// record cannot show it was made before its key was revoked, so a revoked key signs nothing.
func (k TrustedKey) goodAt(at string) error {
	if k.RevokedAt != nil && *k.RevokedAt != "" {
		return notWitnessed("the key %q that signed it was revoked at %s", k.ID, *k.RevokedAt)
	}
	t, err := time.Parse(time.RFC3339, at)
	from, ferr := time.Parse(time.RFC3339, k.ValidFrom)
	if err != nil || ferr != nil || t.Before(from) {
		return notWitnessed("the key %q that signed it was not in use at %q", k.ID, cut(at, 40))
	}
	if k.ValidTo != nil && *k.ValidTo != "" {
		if to, err := time.Parse(time.RFC3339, *k.ValidTo); err != nil || t.After(to) {
			return notWitnessed("the key %q that signed it was not in use at %q", k.ID, cut(at, 40))
		}
	}
	return nil
}

// evidenceRef names one piece of evidence: its slot, its kind, and the bytes' sha256, the address or the id.
func evidenceRef(slot, kind, ref string) string { return slot + "\x00" + kind + "\x00" + ref }

func joinRefs(refs []string) string {
	sort.Strings(refs)
	return strings.Join(refs, "\n")
}

func sentEvidence(es []Evidence) string {
	refs := make([]string, 0, len(es))
	for _, e := range es {
		switch e.Kind {
		case KindURL:
			refs = append(refs, evidenceRef(e.Slot, KindURL, e.URL))
		case KindObservation:
			refs = append(refs, evidenceRef(e.Slot, KindObservation, e.ObservationID))
		default:
			s := sha256.Sum256(e.Bytes)
			refs = append(refs, evidenceRef(e.Slot, KindObject, hex.EncodeToString(s[:])))
		}
	}
	return joinRefs(refs)
}

func signedEvidence(v any) string {
	list, _ := v.([]any)
	refs := make([]string, 0, len(list))
	for _, x := range list {
		e, _ := x.(map[string]any)
		kind := text(e, "kind")
		refs = append(refs, evidenceRef(text(e, "slot"), kind, text(e, map[string]string{KindObject: "sha256", KindURL: "url", KindObservation: "id"}[kind])))
	}
	return joinRefs(refs)
}

// ---------- the key list ----------

// ReadKeyList reads a published key list: a DSSE envelope, or an object that holds one as "envelope", or, as a witness's
// own /.well-known/witness.json does, as "key_list". With trusted set,
// the list counts only when a key already trusted signed it, it is the same witness's, it is not older, and it changes no
// key already known. Without, it is signed by a key of its own, which proves nothing about whose it is: a person must
// accept it (KeyList.Fingerprint).
func ReadKeyList(raw []byte, trusted *KeyList) (*KeyList, error) {
	env := json.RawMessage(raw)
	for i := 0; i < 2; i++ { // the one may hold the other
		var wrap struct {
			Envelope json.RawMessage `json:"envelope"`
			KeyList  json.RawMessage `json:"key_list"`
		}
		if json.Unmarshal(env, &wrap) != nil {
			break
		}
		if len(wrap.KeyList) > 0 {
			env = wrap.KeyList
		} else if len(wrap.Envelope) > 0 {
			env = wrap.Envelope
		}
	}
	bad := func(why string) (*KeyList, error) { return nil, errors.New("the claim witness's key list " + why) }
	var e envelope
	if json.Unmarshal(env, &e) != nil {
		return bad("is not readable")
	}
	payload, err := base64.StdEncoding.Strict().DecodeString(e.Payload)
	if err != nil {
		return bad("is not readable")
	}
	var st struct {
		PredicateType string  `json:"predicateType"`
		Predicate     KeyList `json:"predicate"`
	}
	if json.Unmarshal(payload, &st) != nil || st.PredicateType != listPredicate || st.Predicate.Witness == "" || len(st.Predicate.Keys) == 0 {
		return bad("is not a key list")
	}
	l := &st.Predicate
	by := trusted
	if by == nil {
		by = l
	}
	if _, _, err := by.open(env); err != nil {
		return bad("is not signed by a key that is trusted here")
	}
	if trusted == nil {
		return l, nil
	}
	if l.Witness != trusted.Witness {
		return bad(fmt.Sprintf("is of the witness %q, not %q", cut(l.Witness, 80), trusted.Witness))
	}
	if l.Seq < trusted.Seq {
		return bad("is older than the one known here")
	}
	for _, k := range trusted.Keys {
		if n, ok := l.key(k.ID); !ok || n.Public != k.Public {
			return bad(fmt.Sprintf("changes or leaves out the key %q", k.ID))
		}
	}
	return l, nil
}

// Fingerprint names the list for a person to compare: the witness and the sha256 of its keys' ids and bytes.
func (l *KeyList) Fingerprint() string {
	var b strings.Builder
	for _, k := range l.Keys {
		fmt.Fprintf(&b, "%s %s\n", k.ID, k.Public)
	}
	return l.Witness + " sha256:" + sumHex([]byte(b.String()))
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// FetchKeyList asks the witness at rawURL for its published key list (GET /api/witness/keys on the same host). No key and
// nothing of the user goes with it. The list is not checked here: ReadKeyList does.
func FetchKeyList(ctx context.Context, rawURL string, o Options) ([]byte, error) {
	u, err := checkURL(rawURL)
	if err != nil {
		return nil, err
	}
	return FetchKeyListAt(ctx, (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/api/witness/keys"}).String(), o)
}

// FetchKeyListAt is FetchKeyList from the address of the list itself.
func FetchKeyListAt(ctx context.Context, rawURL string, o Options) ([]byte, error) {
	k, err := checkURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	if o.HTTP != nil {
		cp := *o.HTTP
		client = &cp
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "onedroid-indie/"+o.Version)
	start, status := time.Now(), 0
	var out []byte
	res, err := client.Do(req)
	if err == nil {
		status = res.StatusCode
		out, err = io.ReadAll(io.LimitReader(res.Body, maxKeyList+1))
		res.Body.Close()
		if err == nil && (status != http.StatusOK || len(out) > maxKeyList) {
			err = fmt.Errorf("the claim witness gave no key list (HTTP %d, %d bytes)", status, len(out))
		}
	}
	conn := egress.Conn{TS: start.UTC(), Cmd: o.Cmd, Via: "https", Dest: k.Host, Method: http.MethodGet, Path: k.Path,
		BytesIn: len(out), Millis: time.Since(start).Milliseconds()}
	if err != nil {
		conn.Err = err.Error()
	}
	egress.Append(o.Home, conn)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// verified reads an answer after checking it (VerifyAnswer). When it names a key the list does not hold, the witness may
// have changed its key: the new list is asked for once, and counts only when a key already trusted signed it.
func (c *Client) verified(ctx context.Context, answer json.RawMessage, cl Claim) (Result, error) {
	c.keysMu.Lock()
	list := c.o.Keys
	c.keysMu.Unlock()
	err := list.VerifyAnswer(answer, cl)
	if errors.Is(err, errUnknownKey) {
		raw, ferr := FetchKeyList(ctx, c.o.URL, c.o)
		if ferr != nil {
			return Result{}, notWitnessed("it is signed with a key that is not known here, and the witness's key list could not be read: %v. If its operator changed the key, take the new list in a terminal: onedroid claims remote url %s --keys FILE-OR-ADDRESS", ferr, c.o.URL)
		}
		newer, lerr := ReadKeyList(raw, list)
		if lerr != nil {
			return Result{}, notWitnessed("it is signed with a key that is not known here, and %v", lerr)
		}
		c.keysMu.Lock()
		c.o.Keys = newer
		c.keysMu.Unlock()
		if err = newer.VerifyAnswer(answer, cl); err == nil && c.o.NewKeys != nil {
			c.o.NewKeys(raw)
		}
		if errors.Is(err, errUnknownKey) {
			err = notWitnessed("it is signed with a key that is not in the witness's key list")
		}
	}
	if err != nil {
		return Result{}, err
	}
	return decodeAnswer(answer)
}
