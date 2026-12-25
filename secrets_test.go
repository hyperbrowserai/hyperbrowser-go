package hyperbrowser

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/jose"
)

const secretID = "6f1d3c1e-5b8a-4e6f-9a51-0c2b7f3d9e10"

var platformKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		panic(err)
	}
	return key
})

func publicKeyJSON(key *rsa.PublicKey, kid string) string {
	return fmt.Sprintf(`{"kid":%q,"alg":"RSA-OAEP-256","enc":"A256GCM","jwk":{"kty":"RSA","n":%q,"e":%q,"alg":"RSA-OAEP-256"}}`,
		kid, base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()))
}

// secretsAPI is a small copy of the API's secret storage: it holds one secret.
type secretsAPI struct {
	*httptest.Server
	t *testing.T

	name, protection, secretType string
	versions                     []storedVersion
	requests                     []string
	bodies                       []string
	failVersions                 bool
}

type storedVersion struct{ Envelope, InnerDigest, InnerKid, OuterKid string }

func newSecretsAPI(t *testing.T) *secretsAPI {
	api := &secretsAPI{t: t}
	mux := http.NewServeMux()
	handle := func(pattern string, handler func(*http.Request, []byte) (int, string)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			line := r.Method + " " + r.URL.Path
			if r.URL.RawQuery != "" {
				line += "?" + r.URL.RawQuery
			}
			api.requests = append(api.requests, line)
			api.bodies = append(api.bodies, string(body))
			status, answer := handler(r, body)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, answer)
		})
	}
	version := func(r *http.Request) int {
		if r.PathValue("version") == "latest" {
			return len(api.versions)
		}
		number, _ := strconv.Atoi(r.PathValue("version"))
		return number
	}
	wrapped := func(number int) string {
		stored := api.versions[number-1]
		return fmt.Sprintf(`{"version":%d,"kid":%q,"outerKid":%q,"innerDigest":%q,"envelope":%q}`,
			number, stored.InnerKid, stored.OuterKid, stored.InnerDigest, stored.Envelope)
	}
	handle("GET /api/secrets/public-key", func(*http.Request, []byte) (int, string) {
		return 200, publicKeyJSON(&platformKey().PublicKey, jose.RSAThumbprint(&platformKey().PublicKey))
	})
	handle("POST /api/secrets", func(_ *http.Request, body []byte) (int, string) {
		var in struct{ Name, Protection, Type string }
		noError(t, json.Unmarshal(body, &in))
		api.name, api.protection, api.secretType = in.Name, in.Protection, in.Type
		return 200, api.secret()
	})
	handle("GET /api/secrets", func(*http.Request, []byte) (int, string) {
		return 200, `{"secrets":[{"id":"other","name":"` + api.name + `-2"},` + api.secret() + `],"totalCount":2,"page":1,"perPage":100}`
	})
	handle("GET /api/secrets/{id}", func(r *http.Request, _ []byte) (int, string) {
		if r.PathValue("id") != secretID {
			return 404, `{"message":"no such secret","code":"SECRET_NOT_FOUND"}`
		}
		return 200, api.secret()
	})
	handle("PATCH /api/secrets/{id}", func(*http.Request, []byte) (int, string) { return 200, api.secret() })
	handle("DELETE /api/secrets/{id}", func(r *http.Request, _ []byte) (int, string) {
		return 200, fmt.Sprintf(`{"deleted":true,"id":%q,"name":%q}`, r.PathValue("id"), api.name)
	})
	handle("POST /api/secrets/{id}/versions", func(_ *http.Request, body []byte) (int, string) {
		if api.failVersions {
			return 500, `{"message":"storage is down"}`
		}
		var in storedVersion
		noError(t, json.Unmarshal(body, &in))
		envelope, err := jose.Parse(in.Envelope)
		noError(t, err)
		if in.InnerDigest != "" {
			in.OuterKid = envelope.Header.Kid
		}
		api.versions = append(api.versions, in)
		return 200, fmt.Sprintf(`{"version":%d,"kid":%q}`, len(api.versions), envelope.Header.Kid)
	})
	handle("DELETE /api/secrets/{id}/versions/{version}", func(r *http.Request, _ []byte) (int, string) {
		return 200, fmt.Sprintf(`{"deleted":true,"version":%d}`, version(r))
	})
	handle("GET /api/secrets/{id}/versions/{version}/wrapped", func(r *http.Request, _ []byte) (int, string) {
		return 200, wrapped(version(r))
	})
	handle("PUT /api/secrets/{id}/versions/{version}/wrapping", func(r *http.Request, body []byte) (int, string) {
		var in storedVersion
		noError(t, json.Unmarshal(body, &in))
		stored := &api.versions[version(r)-1]
		if in.InnerDigest != stored.InnerDigest {
			return 409, `{"message":"another value"}`
		}
		envelope, err := jose.Parse(in.Envelope)
		noError(t, err)
		stored.Envelope, stored.OuterKid = in.Envelope, envelope.Header.Kid
		return 200, wrapped(version(r))
	})
	handle("GET /api/vaults", func(*http.Request, []byte) (int, string) {
		return 200, `{"vaults":[{"id":"vlt_1","name":"prod"}],"totalCount":1,"page":1,"perPage":100}`
	})
	handle("GET /api/vaults/{id}/wrapped", func(*http.Request, []byte) (int, string) {
		entry := strings.Replace(wrapped(len(api.versions)), "{", `{"name":"`+api.name+`","secretId":"`+secretID+`",`, 1)
		return 200, `{"id":"vlt_1","name":"prod","entries":{"TOKEN":` + entry + `}}`
	})
	api.Server = httptest.NewServer(mux)
	t.Cleanup(api.Close)
	return api
}

func (a *secretsAPI) secret() string {
	versions := []string{}
	for i, stored := range a.versions {
		versions = append(versions, fmt.Sprintf(`{"version":%d,"outerKid":%q}`, i+1, stored.OuterKid))
	}
	return fmt.Sprintf(`{"id":%q,"name":%q,"type":%q,"protection":%q,"encryptionContext":"ctx:%s","versions":[%s]}`,
		secretID, a.name, a.secretType, a.protection, secretID, strings.Join(versions, ","))
}

// open decrypts an envelope the way the platform does.
func (a *secretsAPI) open(envelope string) string {
	parsed, err := jose.Parse(envelope)
	noError(a.t, err)
	if parsed.Header.Ctx != "ctx:"+secretID {
		a.t.Errorf("encryption context = %q", parsed.Header.Ctx)
	}
	value, err := parsed.OpenRSA(platformKey())
	noError(a.t, err)
	return string(value)
}

func newKey(t *testing.T) *LocalCustomerKey {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	noError(t, err)
	key, err := NewCustomerKey(private, CustomerKeyOptions{})
	noError(t, err)
	return key
}

func TestSecretsCreate(t *testing.T) {
	api := newSecretsAPI(t)
	secret, err := testClient(api.URL).Secrets.Create(ctx, SecretCreateParams{
		Name: "token", Value: []byte("hunter2 ✓"), AllowedOrigins: []string{"https://a.com"}, Metadata: map[string]any{"team": "x", "gone": nil},
	})
	noError(t, err)
	if *secret.LatestVersion != 1 || api.open(api.versions[0].Envelope) != "hunter2 ✓" {
		t.Errorf("secret = %+v", secret)
	}
	checkJSON(t, "body", api.bodies[1], `{"name":"token","metadata":{"team":"x","browser":{"allowedOrigins":["https://a.com"]}}}`)
	if strings.Contains(strings.Join(api.bodies, ""), "hunter2") {
		t.Error("the value was sent unencrypted")
	}

	api = newSecretsAPI(t)
	secret, err = testClient(api.URL).Secrets.Create(ctx, SecretCreateParams{Name: "later", Type: SecretTypeTOTP, Description: "d"})
	noError(t, err)
	if secret.LatestVersion != nil || len(api.requests) != 1 {
		t.Errorf("secret = %+v after %v", secret, api.requests)
	}
	checkJSON(t, "body", api.bodies[0], `{"name":"later","type":"totp","description":"d"}`)
}

func TestSecretsCreateStoresNothing(t *testing.T) {
	api := newSecretsAPI(t)
	secrets := testClient(api.URL).Secrets
	key := newKey(t)
	for name, test := range map[string]struct {
		params SecretCreateParams
		code   string
	}{
		"a bad name":             {SecretCreateParams{Name: "a b"}, "invalid_request"},
		"no value":               {SecretCreateParams{Name: "a", Value: []byte{}}, "invalid_secret_value"},
		"a long value":           {SecretCreateParams{Name: "a", Value: make([]byte, 32<<10+1)}, "invalid_secret_value"},
		"a NUL byte":             {SecretCreateParams{Name: "a", Value: []byte("a\x00")}, "invalid_secret_value"},
		"invalid UTF-8":          {SecretCreateParams{Name: "a", Value: []byte{0xff}}, "invalid_secret_value"},
		"a bad seed":             {SecretCreateParams{Name: "a", Type: SecretTypeTOTP, Value: []byte("hunter2!")}, "invalid_secret_value"},
		"a key for the platform": {SecretCreateParams{Name: "a", Protection: SecretProtectionPlatform, CustomerKey: key}, "invalid_request"},
		"no key":                 {SecretCreateParams{Name: "a", Protection: SecretProtectionCustomer, Value: []byte("v")}, "invalid_request"},
		"origins twice": {SecretCreateParams{
			Name: "a", AllowedOrigins: []string{"https://a"}, Metadata: map[string]any{"browser": 1},
		}, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := secrets.Create(ctx, test.params)
			got := checkError(t, err, test.code, "")
			if strings.Contains(got.Message, "hunter2") {
				t.Error("the message holds the value")
			}
		})
	}
	if len(api.requests) != 0 {
		t.Errorf("requests = %v", api.requests)
	}
}

func TestSecretsCreateWithoutItsValue(t *testing.T) {
	api := newSecretsAPI(t)
	api.failVersions = true
	_, err := testClient(api.URL).Secrets.Create(ctx, SecretCreateParams{Name: "token", Value: []byte("v")})
	got := checkError(t, err, "secret_value_not_stored", "AddVersion")
	if !strings.Contains(string(got.Details), secretID) || !strings.Contains(got.Message, "storage is down") {
		t.Errorf("error = %+v", got)
	}
}

func TestTOTPSeeds(t *testing.T) {
	for seed, valid := range map[string]bool{
		"JBSWY3DPEHPK3PXP": true, "jbsw y3dp-ehpk 3pxp": true, "JBSWY3DP====": true, "\uFEFFJBSWY3DP\r\n": true,
		"otpauth://totp/a:b?secret=JBSWY3DP&issuer=a&algorithm=sha256&digits=8&period=60": true,
		"": false, "JBSWY3DPE": false, "JBSWY3D1": false,
		"otpauth://hotp/a?secret=JBSWY3DP": false, "otpauth://totp/a": false,
		"otpauth://totp/a?secret=JBSWY3DP&digits=7": false, "otpauth://totp/a?secret=JBSWY3DP&period=301": false,
		"otpauth://totp/a?secret=JBSWY3DP&algorithm=MD5": false,
	} {
		if validTOTPSeed(seed) != valid {
			t.Errorf("validTOTPSeed(%q) = %v", seed, !valid)
		}
	}
}

func TestSecretsPublicKeyChecks(t *testing.T) {
	weak, err := rsa.GenerateKey(rand.Reader, 2048)
	noError(t, err)
	good := &platformKey().PublicKey
	for name, body := range map[string]string{
		"another ID":        publicKeyJSON(good, "x"),
		"a weak key":        publicKeyJSON(&weak.PublicKey, jose.RSAThumbprint(&weak.PublicKey)),
		"another algorithm": strings.Replace(publicKeyJSON(good, jose.RSAThumbprint(good)), "RSA-OAEP-256", "RSA1_5", 1),
		"no key":            `{"kid":"x","alg":"RSA-OAEP-256","enc":"A256GCM","jwk":{"kty":"RSA"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			api := newFakeAPI(t, reply{Body: body})
			_, err := api.client().Secrets.Create(ctx, SecretCreateParams{Name: "a", Value: []byte("v")})
			checkError(t, err, "invalid_secrets_public_key", "")
			if len(api.received()) != 1 {
				t.Error("the secret was created")
			}
		})
	}
}

func TestSecretsLookup(t *testing.T) {
	api := newSecretsAPI(t)
	api.name = "token"
	secrets := testClient(api.URL).Secrets
	check := func(want ...string) {
		t.Helper()
		if !slices.Equal(api.requests, want) {
			t.Errorf("requests = %q\nwant %q", api.requests, want)
		}
		api.requests, api.bodies = nil, nil
	}
	search, byID := "GET /api/secrets?limit=100&search=token", "GET /api/secrets/"+secretID

	detail, err := secrets.Get(ctx, " token ")
	noError(t, err)
	if detail.ID != secretID {
		t.Errorf("detail = %+v", detail)
	}
	check(search, byID)

	_, err = secrets.Get(ctx, secretID)
	noError(t, err)
	check(byID)

	// A name can look like an ID.
	other := strings.Replace(secretID, "6", "7", 1)
	api.name = other
	_, err = secrets.Delete(ctx, other)
	noError(t, err)
	check("GET /api/secrets/"+other, "GET /api/secrets?limit=100&search="+other, "DELETE /api/secrets/"+secretID)
	api.name = "token"

	_, err = secrets.Get(ctx, "Token")
	if got := checkError(t, err, "SECRET_NOT_FOUND", `"Token"`); got.StatusCode != 404 {
		t.Errorf("status = %d", got.StatusCode)
	}
	_, err = secrets.Get(ctx, " ")
	checkError(t, err, "invalid_request", "empty")
	api.requests, api.bodies = nil, nil

	_, err = secrets.Update(ctx, "token", SecretUpdateParams{Description: String("")})
	noError(t, err)
	checkJSON(t, "body", api.bodies[1], `{"description":""}`)
	check(search, "PATCH /api/secrets/"+secretID)
	_, err = secrets.SetAllowedOrigins(ctx, "token", []string{"https://a"})
	noError(t, err)
	checkJSON(t, "body", api.bodies[1], `{"metadata":{"browser":{"allowedOrigins":["https://a"]}}}`)
	_, err = secrets.SetAllowedOrigins(ctx, secretID, nil)
	noError(t, err)
	checkJSON(t, "body", api.bodies[3], `{"metadata":{"browser":null}}`)
	api.requests = nil
	deleted, err := secrets.DeleteVersion(ctx, secretID, 3)
	noError(t, err)
	if deleted.Version != 3 {
		t.Errorf("deleted = %+v", deleted)
	}
	check(byID, "DELETE /api/secrets/"+secretID+"/versions/3")
	_, err = secrets.DeleteVersion(ctx, secretID, 0)
	checkError(t, err, "invalid_request", "")
	_, err = secrets.Update(ctx, secretID, SecretUpdateParams{})
	checkError(t, err, "invalid_request", "")
	_, err = secrets.List(ctx, SecretListParams{Search: "tok", Type: SecretTypeTOTP})
	noError(t, err)
	check("GET /api/secrets?search=tok&type=totp")
}

func TestCustomerProtectedSecret(t *testing.T) {
	api := newSecretsAPI(t)
	client := testClient(api.URL)
	first, second := newKey(t), newKey(t)
	_, err := client.Secrets.Create(ctx, SecretCreateParams{Name: "token", Value: []byte("one"), CustomerKey: first})
	noError(t, err)
	if api.protection != "customer" {
		t.Errorf("protection = %q", api.protection)
	}
	_, err = client.Secrets.AddVersion(ctx, "token", SecretAddVersionParams{Value: []byte("two"), CustomerKey: second})
	noError(t, err)
	_, err = client.Secrets.AddVersion(ctx, "token", SecretAddVersionParams{Value: []byte("three")})
	checkError(t, err, "invalid_request", "is customer-protected")
	if parsed, err := jose.Parse(api.versions[0].Envelope); err != nil || parsed.Header.Kid != first.KeyID() {
		t.Error("the value was not wrapped with the customer key")
	}

	keys := []CustomerKey{first, second}
	unwrap := func(version int, want string) SecretReference {
		t.Helper()
		reference, err := client.Secrets.Unwrap(ctx, "token", SecretUnwrapParams{Keys: keys, Version: version})
		noError(t, err)
		if got := api.open(reference.Unwrapped); got != want {
			t.Errorf("version %d = %q, want %q", version, got, want)
		}
		noError(t, reference.check("TOKEN"))
		return reference
	}
	unwrap(1, "one")
	if latest := unwrap(0, "two"); latest.Name != "token" || *latest.Version != 2 {
		t.Errorf("reference = %+v", latest)
	}
	_, err = client.Secrets.Unwrap(ctx, "token", SecretUnwrapParams{Keys: keys[:1]})
	checkError(t, err, "customer_key_mismatch", "version 2 of secret token")
	_, err = client.Secrets.Unwrap(ctx, "token", SecretUnwrapParams{})
	checkError(t, err, "invalid_request", "")

	// Only the first version needs the new key.
	done, err := client.Secrets.Rewrap(ctx, "token", SecretRewrapParams{From: keys[:1], To: second})
	noError(t, err)
	if len(done) != 1 || done[0].Version != 1 || done[0].OuterKeyID != second.KeyID() {
		t.Errorf("rewrapped = %+v", done)
	}
	keys = keys[1:]
	unwrap(1, "one")

	wrapped, err := client.Secrets.GetWrappedVersion(ctx, "token", 1)
	noError(t, err)
	_, err = client.Secrets.ReplaceVersionWrapping(ctx, "token", 1,
		SecretReplaceWrappingParams{Envelope: wrapped.Envelope, InnerDigest: wrapped.InnerDigest})
	noError(t, err)
	_, err = client.Secrets.ReplaceVersionWrapping(ctx, "token", 1, SecretReplaceWrappingParams{})
	checkError(t, err, "invalid_request", "")

	reference, err := client.Vaults.Unwrap(ctx, "prod", keys)
	noError(t, err)
	if entry := reference.Unwrapped["TOKEN"]; reference.Name != "prod" || entry.Version != 2 || api.open(entry.Unwrapped) != "two" {
		t.Errorf("reference = %+v", reference)
	}
	encoded, err := json.Marshal(SandboxExecParams{}.withVault(reference))
	noError(t, err)
	checkJSON(t, "body", string(encoded), fmt.Sprintf(`{"command":"","vault":{"name":"prod","unwrapped":{"TOKEN":{"version":2,"unwrapped":%q}}}}`,
		reference.Unwrapped["TOKEN"].Unwrapped))
	_, err = client.Vaults.Unwrap(ctx, "prod", []CustomerKey{first})
	checkError(t, err, "customer_key_mismatch", "entry TOKEN of vault prod")

	// The digest shows that an envelope holds something else.
	api.versions[1].InnerDigest = "x"
	_, err = client.Secrets.Unwrap(ctx, "token", SecretUnwrapParams{Keys: keys})
	checkError(t, err, "customer_key_unwrap_failed", "digest")
	_, err = client.Secrets.AddVersion(ctx, "token", SecretAddVersionParams{Value: []byte("v"), CustomerKey: nil})
	checkError(t, err, "invalid_request", "")
}

func (p SandboxExecParams) withVault(vault *VaultReference) processStartBody {
	p.Vault = vault
	body, _ := p.body()
	return body
}

func TestVaults(t *testing.T) {
	const vault = `{"id":"vlt_1","name":"prod","entries":{"TOKEN":{"name":"token","secretId":"s","version":2,"protection":"platform"}},"createdAt":"2026-01-02T03:04:05Z"}`
	const found = `{"vaults":[` + vault + `],"totalCount":1,"page":1,"perPage":20}`
	const lookup = "GET /api/vaults?limit=100&search=prod"
	for name, test := range map[string]struct {
		call     func(*VaultsService) (any, error)
		replies  []string
		requests []string
		body     string
	}{
		"List": {func(s *VaultsService) (any, error) { return s.List(ctx, VaultListParams{Search: "p"}) },
			[]string{found}, []string{"GET /api/vaults?search=p"}, ""},
		"Get": {func(s *VaultsService) (any, error) { return s.Get(ctx, "prod") }, []string{found}, []string{lookup}, ""},
		"Create": {func(s *VaultsService) (any, error) {
			return s.Create(ctx, VaultCreateParams{Name: "prod", Entries: map[string]VaultEntryParams{"TOKEN": {Name: "token", Version: Int(2)}}})
		}, []string{vault}, []string{"POST /api/vaults"}, `{"name":"prod","entries":{"TOKEN":{"name":"token","version":2}}}`},
		"Update": {func(s *VaultsService) (any, error) {
			return s.Update(ctx, "prod", VaultUpdateParams{Entries: map[string]*VaultEntryParams{"OLD": nil, "NEW": {Name: "n"}}})
		}, []string{found, vault}, []string{lookup, "PATCH /api/vaults/vlt_1"}, `{"entries":{"OLD":null,"NEW":{"name":"n"}}}`},
		"Delete": {func(s *VaultsService) (any, error) { return s.Delete(ctx, "prod") },
			[]string{found, `{"deleted":true,"id":"vlt_1","name":"prod"}`}, []string{lookup, "DELETE /api/vaults/vlt_1"}, ""},
		"GetWrapped": {func(s *VaultsService) (any, error) { return s.GetWrapped(ctx, "prod") },
			[]string{found, `{"id":"vlt_1","name":"prod","entries":{"A":{"name":"a","secretId":"s","version":1,"envelope":"e"}}}`},
			[]string{lookup, "GET /api/vaults/vlt_1/wrapped"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var replies []reply
			for _, body := range test.replies {
				replies = append(replies, reply{Body: body})
			}
			api := newFakeAPI(t, replies...)
			result, err := test.call(api.client().Vaults)
			noError(t, err)
			var lines []string
			var last recorded
			for _, request := range api.received() {
				last = request
				line := request.Method + " " + request.Path
				if request.Query != "" {
					line += "?" + request.Query
				}
				lines = append(lines, line)
			}
			if !slices.Equal(lines, test.requests) {
				t.Errorf("requests = %q, want %q", lines, test.requests)
			}
			checkJSON(t, "body", last.Body, test.body)
			want := test.replies[len(test.replies)-1]
			if name == "Get" {
				want = vault
			}
			encoded, err := json.Marshal(result)
			noError(t, err)
			checkContains(t, "result", decodeJSON(t, string(encoded)), decodeJSON(t, want))
		})
	}
}

// TestCustomerKeyInterop unwraps what the Node and Python SDKs wrapped.
func TestCustomerKeyInterop(t *testing.T) {
	var fixture struct {
		Context, Inner, InnerDigest string
		Keys                        []struct {
			Label, Algorithm, Kid, WrappedByNode, WrappedByPython string
			PKCS8                                                 string
		}
	}
	readFixture(t, "customer_key_interop.json", &fixture)
	if secretEnvelopeDigest(fixture.Inner) != fixture.InnerDigest {
		t.Error("the digest differs")
	}
	for _, test := range fixture.Keys {
		t.Run(test.Label, func(t *testing.T) {
			block, _ := pem.Decode([]byte(test.PKCS8))
			private, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			noError(t, err)
			key, err := NewCustomerKey(private, CustomerKeyOptions{Algorithm: CustomerKeyAlgorithm(test.Algorithm)})
			noError(t, err)
			if key.KeyID() != test.Kid {
				t.Errorf("ID = %s, want %s", key.KeyID(), test.Kid)
			}
			wrapped, err := key.Wrap(ctx, fixture.Inner, fixture.Context)
			noError(t, err)
			parsed, err := jose.Parse(wrapped)
			noError(t, err)
			if parsed.Header.Alg != test.Algorithm || parsed.Header.Ctx != fixture.Context || parsed.Header.Kid != test.Kid {
				t.Errorf("header = %+v", parsed.Header)
			}
			for name, envelope := range map[string]string{"Node": test.WrappedByNode, "Python": test.WrappedByPython, "Go": wrapped} {
				inner, err := key.Unwrap(ctx, envelope)
				if err != nil || inner != fixture.Inner {
					t.Errorf("unwrap %s's envelope: %q, %v", name, inner, err)
				}
			}
			tampered := wrapped[:len(wrapped)-2] + map[bool]string{true: "BB", false: "AA"}[strings.HasSuffix(wrapped, "AA")]
			_, err = key.Unwrap(ctx, tampered)
			checkError(t, err, "customer_key_unwrap_failed", "")
		})
	}
}

func TestNewCustomerKey(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	noError(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	noError(t, err)
	xKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	noError(t, err)
	for name, test := range map[string]struct {
		key    any
		unwrap bool
	}{
		"RSA": {rsaKey, true}, "RSA public": {&rsaKey.PublicKey, false},
		"ECDSA": {ecKey, true}, "ECDSA public": {&ecKey.PublicKey, false},
		"X25519": {xKey, true}, "X25519 public": {xKey.PublicKey(), false},
	} {
		t.Run(name, func(t *testing.T) {
			key, err := NewCustomerKey(test.key, CustomerKeyOptions{KeyID: "mine"})
			noError(t, err)
			if key.KeyID() != "mine" || key.CanUnwrap() != test.unwrap {
				t.Errorf("key = %s, unwraps = %v", key.KeyID(), key.CanUnwrap())
			}
			wrapped, err := key.Wrap(ctx, "inner", "context")
			noError(t, err)
			inner, err := key.Unwrap(ctx, wrapped)
			if !test.unwrap {
				checkError(t, err, "customer_key_private_key_required", "mine")
			} else if err != nil || inner != "inner" {
				t.Errorf("unwrapped %q, %v", inner, err)
			}
		})
	}
	small, err := rsa.GenerateKey(rand.Reader, 1024)
	if err == nil {
		_, err = NewCustomerKey(small, CustomerKeyOptions{})
		checkError(t, err, "invalid_customer_key", "2048")
	}
	p224, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	noError(t, err)
	for name, call := range map[string]func() (*LocalCustomerKey, error){
		"P-224":   func() (*LocalCustomerKey, error) { return NewCustomerKey(p224, CustomerKeyOptions{}) },
		"nothing": func() (*LocalCustomerKey, error) { return NewCustomerKey(nil, CustomerKeyOptions{}) },
		"RSA with ECDH": func() (*LocalCustomerKey, error) {
			return NewCustomerKey(rsaKey, CustomerKeyOptions{Algorithm: "ECDH-ES"})
		},
		"EC with RSA": func() (*LocalCustomerKey, error) {
			return NewCustomerKey(ecKey, CustomerKeyOptions{Algorithm: "RSA-OAEP-256"})
		},
		"a key ID of UTF": func() (*LocalCustomerKey, error) { return NewCustomerKey(ecKey, CustomerKeyOptions{KeyID: "ü"}) },
	} {
		t.Run(name, func(t *testing.T) {
			key, err := call()
			checkError(t, err, "invalid_customer_key", "")
			if key != nil {
				t.Error("a key was returned")
			}
		})
	}
	one, two := newKey(t), newKey(t)
	wrapped, err := one.Wrap(ctx, "inner", "context")
	noError(t, err)
	_, err = two.Unwrap(ctx, wrapped)
	checkError(t, err, "customer_key_mismatch", "")
	_, err = one.Wrap(ctx, "", "context")
	checkError(t, err, "invalid_request", "")
	_, err = one.Wrap(ctx, "inner", "")
	checkError(t, err, "invalid_request", "")
}

// emptyKey is a CustomerKey of the caller's that misbehaves.
type emptyKey struct{ id string }

func (k emptyKey) KeyID() string                                      { return k.id }
func (emptyKey) Wrap(context.Context, string, string) (string, error) { return "", nil }
func (emptyKey) Unwrap(context.Context, string) (string, error)       { return "", nil }

func TestCustomerKeyThatMisbehaves(t *testing.T) {
	api := newSecretsAPI(t)
	secrets := testClient(api.URL).Secrets
	_, err := secrets.Create(ctx, SecretCreateParams{Name: "a", Value: []byte("v"), CustomerKey: emptyKey{"k"}})
	checkError(t, err, "secret_value_not_stored", "empty envelope")
	_, err = secrets.Create(ctx, SecretCreateParams{Name: "a", Value: []byte("v"), CustomerKey: emptyKey{}})
	checkError(t, err, "invalid_customer_key", "")
	_, err = secrets.Rewrap(ctx, "a", SecretRewrapParams{})
	checkError(t, err, "invalid_request", "nil")
}
