package cmd

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// publicIPStub is a stand-in for the public-address service.
type publicIPStub struct {
	*httptest.Server
	requests atomic.Int32

	mu         sync.Mutex
	reply      string
	status     int
	userAgents []string
}

// answer sets what the stub replies from now on.
func (s *publicIPStub) answer(status int, reply string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.reply = status, reply
}

func (s *publicIPStub) seenUserAgents() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.userAgents...)
}

// newPublicIPStub serves reply and points publicIPService at itself for the
// rest of the test.
func newPublicIPStub(t *testing.T, reply string) *publicIPStub {
	t.Helper()
	stub := &publicIPStub{reply: reply, status: http.StatusOK}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.requests.Add(1)
		stub.mu.Lock()
		stub.userAgents = append(stub.userAgents, r.UserAgent())
		status, body := stub.status, stub.reply
		stub.mu.Unlock()

		w.WriteHeader(status)
		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("writing the public address: %v", err)
		}
	}))
	t.Cleanup(stub.Close)

	previous := publicIPService
	t.Cleanup(func() { publicIPService = previous })
	publicIPService = stub.URL + "/ip"
	return stub
}

// localConnectivityProbe makes the connectivity check succeed without the
// internet, by pointing it at a listener on this machine.
func localConnectivityProbe(t *testing.T) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Errorf("closing the connectivity listener: %v", closeErr)
		}
	})

	previous := connectivityProbeAddress
	t.Cleanup(func() { connectivityProbeAddress = previous })
	connectivityProbeAddress = listener.Addr().String()
}

func TestCheckInternetConnectivity(t *testing.T) {
	// TestMain points the probe at a port nothing listens on.
	if checkInternetConnectivity(t.Context()) {
		t.Error("checkInternetConnectivity() = true with nothing listening")
	}
	localConnectivityProbe(t)
	if !checkInternetConnectivity(t.Context()) {
		t.Error("checkInternetConnectivity() = false with a listener at the probe's address")
	}
}

// homeNetwork is a machine on a home network that reaches the internet.
func homeNetwork() *NetworkDetails {
	return &NetworkDetails{
		InternetOK:     true,
		DefaultGateway: "192.0.2.1",
		Interfaces: []InterfaceInfo{
			{Name: "lo", IP: "127.0.0.1", Status: ifaceStatusUp, IsLoopback: true},
			{Name: "eth0", IP: "192.0.2.10", Status: ifaceStatusUp},
		},
	}
}

func TestPublicIP_IsAskedOverHTTPWithAPlainUserAgent(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	stub := newPublicIPStub(t, "203.0.113.7\n")

	if got := publicIPOf(t.Context(), homeNetwork()); got != "203.0.113.7" {
		t.Errorf("publicIPOf() = %q, want 203.0.113.7", got)
	}
	if agents := stub.seenUserAgents(); len(agents) != 1 || agents[0] != "allbctl" {
		t.Errorf("User-Agent headers = %q, want one request as allbctl", agents)
	}
}

func TestPublicIP_AnUnchangedNetworkIsNotAskedAgainWithinTheHour(t *testing.T) {
	logs := captureDebugLogs(t)
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	stub := newPublicIPStub(t, "203.0.113.7")

	ask := func(details *NetworkDetails) string {
		t.Helper()
		// A new run of allbctl each time.
		updateAnswers = answerCacheIn(dir, clock, false)
		return publicIPOf(t.Context(), details)
	}

	for range 3 {
		if got := ask(homeNetwork()); got != "203.0.113.7" {
			t.Fatalf("publicIPOf() = %q, want 203.0.113.7", got)
		}
		clock.Advance(10 * time.Minute)
	}
	if got := stub.requests.Load(); got != 1 {
		t.Fatalf("the service was asked %d times in three runs on one network, want once", got)
	}
	for _, want := range []string{answerCacheMissMessage, answerCacheHitMessage, `"kind":"public-ip"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the debug log lacks %s:\n%s", want, logs.String())
		}
	}

	// Another network (a café, a VPN that came up): the address is not the
	// same any more.
	stub.answer(http.StatusOK, "198.51.100.20")
	cafe := homeNetwork()
	cafe.DefaultGateway = "192.0.2.129"
	cafe.Interfaces[1].IP = "192.0.2.140"
	if got := ask(cafe); got != "198.51.100.20" {
		t.Errorf("publicIPOf() on another network = %q, want 198.51.100.20", got)
	}
	if got := stub.requests.Load(); got != 2 {
		t.Errorf("the service was asked %d times, want 2", got)
	}

	// Whatever the fingerprint says, the address is not kept forever.
	clock.Advance(publicIPTTL + time.Minute)
	ask(cafe)
	if got := stub.requests.Load(); got != 3 {
		t.Errorf("the service was asked %d times after %v, want 3", got, publicIPTTL)
	}
}

func TestPublicIP_RefreshAsksAgain(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	stub := newPublicIPStub(t, "203.0.113.7")

	publicIPOf(t.Context(), homeNetwork())
	updateAnswers = answerCacheIn(dir, clock, true)
	stub.answer(http.StatusOK, "203.0.113.8")
	if got := publicIPOf(t.Context(), homeNetwork()); got != "203.0.113.8" {
		t.Errorf("publicIPOf() with --refresh = %q, want the new answer 203.0.113.8", got)
	}
	if got := stub.requests.Load(); got != 2 {
		t.Errorf("the service was asked %d times, want 2", got)
	}
}

func TestPublicIP_AFailureIsRememberedBriefly(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	stub := newPublicIPStub(t, "")
	stub.answer(http.StatusServiceUnavailable, "try later")

	ask := func() string {
		updateAnswers = answerCacheIn(dir, clock, false)
		return publicIPOf(t.Context(), homeNetwork())
	}
	if got := ask(); got != "" {
		t.Errorf("publicIPOf() of a failing service = %q, want none", got)
	}
	ask()
	if got := stub.requests.Load(); got != 1 {
		t.Errorf("a failing service was asked %d times in two runs, want once", got)
	}

	stub.answer(http.StatusOK, "203.0.113.7")
	clock.Advance(publicIPFailureTTL + time.Second)
	if got := ask(); got != "203.0.113.7" {
		t.Errorf("publicIPOf() once the service works again = %q, want 203.0.113.7", got)
	}
}

func TestPublicIP_OnlyAnIPv4AddressIsAccepted(t *testing.T) {
	tests := []struct {
		name  string
		reply string
		want  string
	}{
		{"an address", "203.0.113.7", "203.0.113.7"},
		{"an address with surrounding whitespace", "  203.0.113.7\r\n", "203.0.113.7"},
		{"a page of HTML", "<html><body>203.0.113.7</body></html>", ""},
		{"three dots but no address", "not.an.ip.address", ""},
		{"an IPv6 address", "2001:db8::7", ""},
		{"nothing", "", ""},
		{"more than an address", "203.0.113.7" + strings.Repeat(" ", 200) + "203.0.113.8", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useUpdateAnswers(t, newTestClock())
			newPublicIPStub(t, tt.reply)
			if got := publicIPOf(t.Context(), homeNetwork()); got != tt.want {
				t.Errorf("publicIPOf() for the reply %q = %q, want %q", tt.reply, got, tt.want)
			}
		})
	}
}

func TestPublicIP_IsNotAskedForWhenOffline(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	stub := newPublicIPStub(t, "203.0.113.7")

	offline := homeNetwork()
	offline.InternetOK = false
	if got := publicIPOf(t.Context(), offline); got != "" {
		t.Errorf("publicIPOf() offline = %q, want none", got)
	}
	if got := stub.requests.Load(); got != 0 {
		t.Errorf("the service was asked %d times while offline, want never", got)
	}
}

func TestPublicIP_AServiceThatDoesNotAnswerIsGivenUpOn(t *testing.T) {
	useUpdateAnswers(t, newTestClock())

	// Accepts connections and never replies.
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Errorf("closing the listener: %v", closeErr)
		}
	})

	previousService, previousClient := publicIPService, publicIPClient
	t.Cleanup(func() { publicIPService, publicIPClient = previousService, previousClient })
	publicIPService = "http://" + listener.Addr().String() + "/ip"
	publicIPClient = newPublicIPClient(100 * time.Millisecond)

	start := time.Now()
	if got := publicIPOf(t.Context(), homeNetwork()); got != "" {
		t.Errorf("publicIPOf() of a silent service = %q, want none", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("gave up on a silent service after %v, want about 100ms", elapsed)
	}
}

func TestPublicIP_IsNotRedirectedToAnotherHost(t *testing.T) {
	useUpdateAnswers(t, newTestClock())
	elsewhere := newPublicIPStub(t, "203.0.113.7")
	redirector := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/ip", http.StatusFound))
	t.Cleanup(redirector.Close)
	publicIPService = redirector.URL + "/ip"

	if got := publicIPOf(t.Context(), homeNetwork()); got != "" {
		t.Errorf("publicIPOf() through a redirect = %q, want none", got)
	}
	if got := elsewhere.requests.Load(); got != 0 {
		t.Errorf("the redirect was followed to another host %d times", got)
	}
}

func TestNetworkFingerprint(t *testing.T) {
	base := networkFingerprint(homeNetwork())
	if base != networkFingerprint(homeNetwork()) {
		t.Error("the same network has two fingerprints")
	}

	reordered := homeNetwork()
	reordered.Interfaces[0], reordered.Interfaces[1] = reordered.Interfaces[1], reordered.Interfaces[0]
	if networkFingerprint(reordered) != base {
		t.Error("the order the interfaces are listed in changes the fingerprint")
	}

	changes := map[string]func(*NetworkDetails){
		"another gateway":   func(d *NetworkDetails) { d.DefaultGateway = "192.0.2.129" },
		"another address":   func(d *NetworkDetails) { d.Interfaces[1].IP = "192.0.2.11" },
		"an interface down": func(d *NetworkDetails) { d.Interfaces[1].Status = ifaceStatusDown },
		"a VPN tunnel coming": func(d *NetworkDetails) {
			d.Interfaces = append(d.Interfaces, InterfaceInfo{Name: "utun4", IP: "198.51.100.2", Status: ifaceStatusUp})
		},
	}
	for name, change := range changes {
		details := homeNetwork()
		change(details)
		if networkFingerprint(details) == base {
			t.Errorf("%s does not change the fingerprint", name)
		}
	}

	for _, secret := range []string{"192.0.2.1", "192.0.2.10", "eth0"} {
		if strings.Contains(base, secret) {
			t.Errorf("the fingerprint %q holds %q; it must be a digest", base, secret)
		}
	}
}

func TestPublicIP_TheCacheHoldsNoLocalAddress(t *testing.T) {
	dir := useUpdateAnswers(t, newTestClock())
	newPublicIPStub(t, "203.0.113.7")
	publicIPOf(t.Context(), homeNetwork())

	cached := cacheFileContents(t, dir)
	if len(cached) != 1 {
		t.Fatalf("the cache holds %d entries, want 1", len(cached))
	}
	for _, content := range cached {
		if !strings.Contains(content, "203.0.113.7") {
			t.Errorf("the cache entry lacks the public address:\n%s", content)
		}
		for _, local := range []string{"192.0.2.1", "192.0.2.10", "eth0"} {
			if strings.Contains(content, local) {
				t.Errorf("the cache entry holds %q, part of the local network's state:\n%s", local, content)
			}
		}
	}
}
