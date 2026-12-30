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
	"regexp"
	"slices"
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

// ErrOlderKeyList: the list has a lower number than the one it is compared with.
var ErrOlderKeyList = errors.New("the claim witness's key list is older than the one known here")

// errUnknownKey: the record names a key the list does not hold: the list is out of date, or the record is not the witness's.
var errUnknownKey = errors.New("the claim witness's answer is signed with a key that is not in its key list")

// NotTakenError: the witness answered, so the call was paid for, but the answer does not count here.
type NotTakenError struct {
	Credits int  // what the answer says the call cost
	Behind  bool // it is signed with a key that nothing known here leads to: no other answer of this witness counts now either
	Refused bool // ... and its key list does not help: that stays so until the list, or what is known here, changes
	Err     error
}

func (e *NotTakenError) Error() string {
	if e.Credits > 0 {
		return e.Err.Error() + " (the call was paid for)"
	}
	return e.Err.Error()
}

func (e *NotTakenError) Unwrap() error { return e.Err }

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
	known := false
	for _, s := range e.Signatures {
		k, ok := l.key(s.KeyID)
		if !ok {
			continue
		}
		known = true
		if k.signed(e.PayloadType, payload, s.Sig) {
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

// signedView checks that answer (record_id, envelope, disclosure) is signed by a key of l that was good at its time and has
// the id of what was signed, and returns what was judged: {claim, evidence, ...} as it was signed or committed to.
func (l *KeyList) signedView(answer json.RawMessage) (map[string]any, error) {
	var a struct {
		RecordID   string          `json:"record_id"`
		Envelope   json.RawMessage `json:"envelope"`
		Disclosure json.RawMessage `json:"disclosure"`
	}
	if err := json.Unmarshal(answer, &a); err != nil || len(a.Envelope) == 0 {
		return nil, notWitnessed("it holds no signed record")
	}
	payload, key, err := l.open(a.Envelope)
	if err != nil {
		return nil, err
	}
	if a.RecordID != sumHex(payload) {
		return nil, notWitnessed("its record id %q is not the id of what was signed", cut(a.RecordID, 80))
	}
	var st statement
	if decodeNumbers(payload, &st) != nil || st.PredicateType != claimPredicate || len(st.Subject) != 1 {
		return nil, notWitnessed("the signed record is not about a claim")
	}
	p := st.Predicate
	if id := text(p, "witness", "id"); id != l.Witness {
		return nil, notWitnessed("the signed record is of the witness %q, not %q", cut(id, 80), l.Witness)
	}
	if id := text(p, "witness", "key_id"); id != key.ID {
		return nil, notWitnessed("the signed record names the key %q, and %q signed it", cut(id, 80), key.ID)
	}
	if err := key.goodAt(text(p, "witnessed_at")); err != nil {
		return nil, err
	}
	// what was judged: in the record itself when it is public, else in the disclosure the record commits to
	subject := st.Subject[0].Digest.SHA256
	if text(p, "visibility") == "public" {
		if subject != canonicalSum(nil, nil, p["claim"]) {
			return nil, notWitnessed("the signed record's id is not its claim's")
		}
		return p, nil
	}
	var d struct {
		Salt string         `json:"salt"`
		Body map[string]any `json:"body"`
	}
	if decodeNumbers(a.Disclosure, &d) != nil {
		return nil, notWitnessed("it does not disclose the claim it judged")
	}
	salt, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(d.Salt, "="))
	if err != nil || len(salt) == 0 {
		return nil, notWitnessed("it does not disclose the claim it judged")
	}
	if subject != canonicalSum([]byte("witness-commit/1|claim|"), salt, d.Body["claim"]) ||
		text(p, "body_commitment") != canonicalSum([]byte("witness-commit/1|body|"), salt, d.Body) {
		return nil, notWitnessed("the claim and evidence it discloses are not the ones that were signed")
	}
	return d.Body, nil
}

// VerifyAnswer checks an answer (signedView) and that what was signed is the answer to cl: the same five fields, and the
// same evidence.
func (l *KeyList) VerifyAnswer(answer json.RawMessage, cl Claim) error {
	_, err := l.answerView(answer, cl)
	return err
}

// answerView is VerifyAnswer, with what was judged (signedView).
func (l *KeyList) answerView(answer json.RawMessage, cl Claim) (map[string]any, error) {
	view, err := l.signedView(answer)
	if err != nil {
		return nil, err
	}
	sent, err := wireClaim(cl)
	if err != nil {
		return nil, err
	}
	want, _ := Canonical(sent)
	if got, err := Canonical(view["claim"]); err != nil || !bytes.Equal(got, want) {
		return nil, notWitnessed("the signed record is about another claim than the one sent")
	}
	if got, want := signedEvidence(view["evidence"]), sentEvidence(cl.Evidence); got != want {
		return nil, notWitnessed("the signed record is about other evidence than what was sent")
	}
	return view, nil
}

// ReadAnswer is an answer kept earlier ({record_id, envelope, disclosure}), read after the same check.
func (l *KeyList) ReadAnswer(kept json.RawMessage, cl Claim) (Result, error) {
	view, err := l.answerView(kept, cl)
	if err != nil {
		return Result{}, err
	}
	return decodeAnswer(kept, view)
}

// JudgedClaim is the claim a record is about, as it was signed.
type JudgedClaim struct {
	Method    string
	Params    map[string]any
	Assertion bool
	Statement string
	URLs      []string // the addresses of its url evidence
}

// ReadRecord is an answer kept earlier, checked without the claim that was sent, for a reader that has the claim's words but
// not its evidence any more: the caller compares the claim it names.
func (l *KeyList) ReadRecord(kept json.RawMessage) (Result, JudgedClaim, error) {
	view, err := l.signedView(kept)
	if err != nil {
		return Result{}, JudgedClaim{}, err
	}
	c := JudgedClaim{Method: text(view, "claim", "method"), Statement: text(view, "claim", "statement")}
	c.Params, _ = field(view, "claim", "params").(map[string]any)
	c.Assertion, _ = field(view, "claim", "assertion").(bool)
	items, _ := view["evidence"].([]any)
	for _, x := range items {
		if e, _ := x.(map[string]any); text(e, "kind") == KindURL {
			c.URLs = append(c.URLs, text(e, "url"))
		}
	}
	r, err := decodeAnswer(kept, view)
	return r, c, err
}

// WitnessOf is the witness a kept record names, before anything is checked: it says whose keys to check it with.
func WitnessOf(kept json.RawMessage) string {
	var a struct {
		Envelope envelope `json:"envelope"`
	}
	if json.Unmarshal(kept, &a) != nil {
		return ""
	}
	payload, err := base64.StdEncoding.Strict().DecodeString(a.Envelope.Payload)
	var st statement
	if err != nil || decodeNumbers(payload, &st) != nil {
		return ""
	}
	return text(st.Predicate, "witness", "id")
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
// own /.well-known/witness.json does, as "key_list".
//
// Every signature on it must verify with a key it holds, and from its second list on a witness signs with two: the key
// that ends and the key that starts. With trusted set, the list counts only when the key that was in use in trusted signed
// it. A key that ended or was revoked there names no new key: whoever holds an old key could name one of their own.
// It is the same witness's, it is not older, and it changes no key already known: not its bytes, and it takes no end and no
// revocation back. Without trusted, nothing says whose it is: a person must accept it (KeyList.Fingerprint).
//
// A key that was stolen and is still in use here can name a new one: nothing on this machine tells that list from the
// witness's own.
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
	if !reName.MatchString(l.Witness) {
		return bad("names its witness with something else than up to 60 letters, digits and . _ : -")
	}
	held := map[string]bool{}
	for _, k := range l.Keys {
		if !reName.MatchString(k.ID) || held[k.ID] {
			return bad("holds a key without a usable name, or two of one name")
		}
		held[k.ID] = true
	}
	signers, err := l.signers(e, payload)
	if err != nil {
		return bad(err.Error())
	}
	if l.Seq > 1 && (len(signers) < 2 || !slices.ContainsFunc(signers, TrustedKey.inUse)) {
		return bad("is not signed by both the key that ended and the key in use")
	}
	if trusted == nil {
		return l, nil
	}
	if l.Witness != trusted.Witness {
		return bad(fmt.Sprintf("is of the witness %q, not %q", cut(l.Witness, 80), trusted.Witness))
	}
	if l.Seq < trusted.Seq {
		return nil, ErrOlderKeyList
	}
	for _, k := range trusted.Keys {
		n, ok := l.key(k.ID)
		if !ok || n.Public != k.Public || n.Alg != k.Alg || n.ValidFrom != k.ValidFrom {
			return bad(fmt.Sprintf("changes or leaves out the key %q", k.ID))
		}
		if takenBack(k.ValidTo, n.ValidTo) || takenBack(k.RevokedAt, n.RevokedAt) {
			return bad(fmt.Sprintf("takes back that the key %q ended or was revoked", k.ID))
		}
	}
	if l.Seq == trusted.Seq {
		if len(l.Keys) != len(trusted.Keys) {
			return bad("has the number of the one known here, and other keys")
		}
		return trusted, nil // the same list again
	}
	if !slices.ContainsFunc(signers, func(s TrustedKey) bool { k, ok := trusted.key(s.ID); return ok && k.inUse() }) {
		return bad("is not signed by the key that is in use here. If the witness changed its key more than once since: update Indie, or, for a private instance, take the list from its operator (--keys)")
	}
	return l, nil
}

// reName is what a witness and a key may be called: a person reads these names beside the fingerprint, so there is nothing in
// them that could move or hide text, and no room for a fingerprint.
var reName = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,60}$`)

func (k TrustedKey) inUse() bool { return empty(k.ValidTo) && empty(k.RevokedAt) }

func empty(t *string) bool { return t == nil || *t == "" }

// takenBack says whether a time that was set is gone, or later.
func takenBack(was, is *string) bool {
	if empty(was) {
		return false
	}
	if empty(is) {
		return true
	}
	a, aerr := time.Parse(time.RFC3339, *was)
	b, berr := time.Parse(time.RFC3339, *is)
	return aerr != nil || berr != nil || b.After(a)
}

// signers are the keys of the list that signed the envelope e of it, each once. A signature that does not verify with a key
// of the list is an error.
func (l *KeyList) signers(e envelope, payload []byte) ([]TrustedKey, error) {
	var out []TrustedKey
	if e.PayloadType != statementType {
		return nil, errors.New("is not a signed statement")
	}
	for _, s := range e.Signatures {
		k, ok := l.key(s.KeyID)
		if !ok || !k.signed(e.PayloadType, payload, s.Sig) {
			return nil, errors.New("holds a signature that does not verify with its own keys")
		}
		if !slices.ContainsFunc(out, func(o TrustedKey) bool { return o.Public == k.Public }) {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("is not signed")
	}
	return out, nil
}

// signed says whether sig is the key's signature of a DSSE envelope's payload.
func (k TrustedKey) signed(payloadType string, payload []byte, sig string) bool {
	pub, perr := base64.StdEncoding.DecodeString(k.Public)
	raw, serr := base64.StdEncoding.Strict().DecodeString(sig)
	msg := append([]byte(fmt.Sprintf("DSSEv1 %d %s %d ", len(payloadType), payloadType, len(payload))), payload...)
	return perr == nil && serr == nil && len(pub) == ed25519.PublicKeySize && k.Alg == "ed25519" && ed25519.Verify(pub, msg, raw)
}

// Fingerprint is what a person compares: the sha256 of the ids and bytes of the list's keys.
func (l *KeyList) Fingerprint() string {
	var b strings.Builder
	for _, k := range l.Keys {
		fmt.Fprintf(&b, "%s %s\n", k.ID, k.Public)
	}
	return "sha256:" + sumHex([]byte(b.String()))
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
// have changed its key: the new list is asked for once, and counts only when the key in use here signed it (ReadKeyList).
// An answer that does not count is a *NotTakenError.
func (c *Client) verified(ctx context.Context, answer json.RawMessage, cl Claim) (Result, error) {
	no := &NotTakenError{Credits: priceOf(answer)}
	c.keysMu.Lock()
	list := c.o.Keys
	c.keysMu.Unlock()
	view, err := list.answerView(answer, cl)
	if errors.Is(err, errUnknownKey) {
		no.Behind = true
		raw, ferr := FetchKeyList(ctx, c.o.URL, c.o)
		if ferr != nil {
			no.Refused = ctx.Err() == nil // out of time says nothing about the list
			no.Err = notWitnessed("it is signed with a key that is not known here, and the witness's key list could not be read: %v. If its operator changed the key, take the new list in a terminal: onedroid claims remote url %s --keys FILE-OR-ADDRESS", ferr, c.o.URL)
			return Result{}, no
		}
		newer, lerr := ReadKeyList(raw, list)
		if lerr != nil {
			no.Refused, no.Err = true, notWitnessed("it is signed with a key that is not known here, and %v", lerr)
			return Result{}, no
		}
		c.keysMu.Lock()
		c.o.Keys = newer
		c.keysMu.Unlock()
		if view, err = newer.answerView(answer, cl); err == nil && c.o.NewKeys != nil {
			c.o.NewKeys(raw)
		}
		if errors.Is(err, errUnknownKey) {
			err = notWitnessed("it is signed with a key that is not in the witness's key list")
		} else {
			no.Behind = false
		}
	}
	if err == nil {
		var r Result
		if r, err = decodeAnswer(answer, view); err == nil {
			return r, nil
		}
	}
	no.Err = err
	return Result{}, no
}

// priceOf is what an answer says it cost, 0 when it does not say.
func priceOf(answer json.RawMessage) int {
	var a struct {
		Price struct {
			Credits int `json:"credits"`
		} `json:"price"`
	}
	_ = json.Unmarshal(answer, &a)
	return max(0, a.Price.Credits)
}
