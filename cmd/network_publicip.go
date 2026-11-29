package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// The address the machine has on the internet can only be learned by asking
// someone out there, so it is the one line of the network section that
// leaves the machine. It is asked for as rarely as is honest: the answer
// only changes when the network the machine is on does, so it is kept under
// a fingerprint of that network and asked for again when the fingerprint
// changes, after publicIPTTL, and with --refresh.
const (
	// publicIPTTL is how long the address is served from the cache while
	// the local network looks the same. An internet provider may hand out
	// a new address without anything changing locally.
	publicIPTTL = time.Hour
	// publicIPFailureTTL is how long a failed look-up is remembered, so
	// that a service that is down does not cost every run its timeout.
	publicIPFailureTTL = 5 * time.Minute
	// publicIPTimeout bounds the whole request.
	publicIPTimeout = 2 * time.Second
	// publicIPMaxReply is how much of the reply is read: the longest IPv4
	// address has 15 characters.
	publicIPMaxReply = 64

	answerKindPublicIP = "public-ip"
	publicIPv4Name     = "ipv4"
)

// publicIPService is asked for the address this machine has on the
// internet; it replies with nothing but the address. Tests point it at a
// server of their own.
var publicIPService = "https://ifconfig.me/ip"

// publicIPClient makes the request. Tests replace it to shorten the timeout.
var publicIPClient = newPublicIPClient(publicIPTimeout)

// newPublicIPClient returns a client that connects over IPv4 only (the
// service replies with the address it was reached from, and an IPv4 address
// is what is shown), gives up after timeout and follows no redirect: the
// request goes to publicIPService and nowhere else.
func newPublicIPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp4", address)
			},
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			// One request per run: there is nothing to keep open.
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// publicIPOf returns the public IPv4 address of the machine whose network
// is described by details, or "" when the machine is offline or the address
// cannot be learned.
func publicIPOf(ctx context.Context, details *NetworkDetails) string {
	if !details.InternetOK {
		// Offline: there is no one to ask, and no reason to wait.
		return ""
	}
	query := answerQuery{
		Kind:       answerKindPublicIP,
		Name:       publicIPv4Name,
		Version:    networkFingerprint(details),
		TTL:        publicIPTTL,
		FailureTTL: publicIPFailureTTL,
	}
	address, err := cachedAnswerFor(ctx, updateAnswers, query, fetchPublicIP)
	if err != nil {
		telemetry.Logger.DebugContext(ctx, "status.network: public address unknown", "error", err.Error())
		return ""
	}
	return address
}

// networkFingerprint identifies the network the machine is on by what is
// known locally: the default gateway and the address and state of every
// interface. Joining another network, or a VPN tunnel coming up or going
// down, changes it. It is a digest: no address ends up in the cache.
func networkFingerprint(details *NetworkDetails) string {
	interfaces := make([]string, 0, len(details.Interfaces))
	for _, iface := range details.Interfaces {
		interfaces = append(interfaces, iface.Name+"|"+iface.IP+"|"+iface.Status)
	}
	slices.Sort(interfaces)
	return digest(publicIPService + "\n" + details.DefaultGateway + "\n" + strings.Join(interfaces, "\n"))
}

// fetchPublicIP asks publicIPService for this machine's public address.
func fetchPublicIP(ctx context.Context) (address string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, publicIPService, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("building the public address request: %w", err)
	}
	// Without a User-Agent Go sends its own version.
	req.Header.Set("User-Agent", "allbctl")
	req.Header.Set("Accept", "text/plain")

	resp, err := publicIPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("asking for the public address: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing the public address reply: %w", closeErr)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("asking for the public address: unexpected status %s", resp.Status)
	}

	// One byte more than is accepted, so that a longer reply is noticed
	// rather than cut down to something that looks like an address.
	reply, err := io.ReadAll(io.LimitReader(resp.Body, publicIPMaxReply+1))
	if err != nil {
		return "", fmt.Errorf("reading the public address: %w", err)
	}
	parsed, err := netip.ParseAddr(strings.TrimSpace(string(reply)))
	if len(reply) > publicIPMaxReply || err != nil || !parsed.Is4() {
		return "", errors.New("the public address service did not reply with an IPv4 address")
	}
	return parsed.String(), nil
}
