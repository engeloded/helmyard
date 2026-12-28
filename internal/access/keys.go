package access

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"sync"
	"time"
)

const (
	fetchTimeout = 10 * time.Second
	// fetchPause is how soon the keys are asked for again, whatever comes in.
	fetchPause = time.Minute
	// freshFor is when they are asked for again on the side, and goodFor when they are not used any more
	// without an answer. A key that was withdrawn is so not good for ever.
	freshFor = time.Hour
	goodFor  = 24 * time.Hour

	maxKeySet = 1 << 20
	maxKeys   = 32
	minBits   = 2048
	maxBits   = 8192
)

var errKeys = errors.New("access: the keys of the team could not be read")

// keys are those with which the team signs its tokens.
type keys struct {
	address string
	client  *http.Client
	now     func() time.Time

	// fetching is held while they are asked for, so that a slow answer holds up nobody whose key is known.
	fetching sync.Mutex
	mu       sync.Mutex
	known    map[string]*rsa.PublicKey
	got      time.Time // when they came
	asked    time.Time // when they were last asked for, whatever came
}

func newKeys(address string, transport http.RoundTripper, now func() time.Time) *keys {
	return &keys{address: address, now: now, client: &http.Client{
		Transport: transport, Timeout: fetchTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// get is the key with this id, nil for one that is not there. No keys, no entry.
func (k *keys) get(ctx context.Context, id string) *rsa.PublicKey {
	key, age := k.look(id)
	if key != nil && age < freshFor {
		return key
	}
	if key != nil && age < goodFor {
		if k.fetching.TryLock() {
			go func() {
				defer k.fetching.Unlock()
				k.refresh(context.WithoutCancel(ctx))
			}()
		}
		return key
	}
	k.fetching.Lock()
	defer k.fetching.Unlock()
	k.refresh(ctx)
	if key, age = k.look(id); age < goodFor {
		return key
	}
	return nil
}

func (k *keys) look(id string) (key *rsa.PublicKey, age time.Duration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	age = k.now().Sub(k.got)
	if age < 0 { // the clock was put back, so it says nothing of how old they are
		age = goodFor
	}
	return k.known[id], age
}

// refresh asks unless that was just done. The caller holds fetching.
func (k *keys) refresh(ctx context.Context) {
	k.mu.Lock()
	now := k.now()
	since := now.Sub(k.asked)
	tooSoon := !k.asked.IsZero() && since >= 0 && since < fetchPause
	if !tooSoon {
		k.asked = now
	}
	k.mu.Unlock()
	if tooSoon {
		return
	}
	// Whoever asked first may leave, and the others wait for the same answer.
	if err := k.fetch(context.WithoutCancel(ctx)); err != nil {
		log.Printf("%v", err)
	}
}

func (k *keys) fetch(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.address, nil)
	if err != nil {
		return errKeys
	}
	res, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: no answer", errKeys)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", errKeys, res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxKeySet+1))
	if err != nil || len(raw) > maxKeySet {
		return errKeys
	}
	known, err := parseKeys(raw)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.known, k.got = known, k.now()
	return nil
}

// parseKeys takes the RSA keys for RS256 of a key set, and leaves every other one out.
func parseKeys(raw []byte) (map[string]*rsa.PublicKey, error) {
	var set struct {
		Keys []struct {
			ID   string `json:"kid"`
			Type string `json:"kty"`
			Alg  string `json:"alg"`
			Use  string `json:"use"`
			N    string `json:"n"`
			E    string `json:"e"`
		} `json:"keys"`
	}
	if json.Unmarshal(raw, &set) != nil || len(set.Keys) > maxKeys {
		return nil, errKeys
	}
	known := map[string]*rsa.PublicKey{}
	for _, one := range set.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(one.N)
		e, errE := base64.RawURLEncoding.DecodeString(one.E)
		if one.ID == "" || one.Type != "RSA" || one.Alg != "RS256" || one.Use != "sig" || errN != nil || errE != nil || len(e) > 4 {
			continue
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if key.N.BitLen() < minBits || key.N.BitLen() > maxBits || key.E < 3 || key.E%2 == 0 {
			continue
		}
		known[one.ID] = key
	}
	if len(known) == 0 {
		return nil, errKeys
	}
	return known, nil
}
