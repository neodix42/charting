package networkinfo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type publicIPTransport func(*http.Request) (*http.Response, error)

func (f publicIPTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type publicIPBody struct {
	io.Reader
	closed bool
	read   int
}

func (b *publicIPBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	b.read += n
	return n, err
}

func (b *publicIPBody) Close() error { b.closed = true; return nil }

func publicIPTestClient(transport publicIPTransport) *http.Client {
	client := *publicIPClient
	client.Transport = transport
	return &client
}

func TestPublicIPReportsCanonicalIPv4AndIPv6WithoutAccountInformation(t *testing.T) {
	checked := time.Date(2026, 12, 1, 12, 34, 56, 123000000, time.UTC)
	for _, tc := range []struct{ name, response, want string }{
		{"IPv4", `{"ip":"203.0.113.42"}`, "203.0.113.42"},
		{"IPv6", `{"ip":"2001:db8:0:0:0:0:0:42"}`, "2001:db8::42"},
		{"mapped IPv4", `{"ip":"::ffff:203.0.113.42"}`, "203.0.113.42"},
		{"whitespace", `{"ip":" 203.0.113.42 "}`, "203.0.113.42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &publicIPBody{Reader: strings.NewReader(tc.response)}
			calls := 0
			client := publicIPTestClient(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodGet || request.URL.String() != "https://api64.ipify.org?format=json" || request.Body != nil || request.URL.User != nil {
					t.Fatal("lookup did not use the fixed read-only public endpoint", request.Method, request.URL)
				}
				if request.Header.Get("Authorization") != "" || request.Header.Get("Cookie") != "" || request.Header.Get("Accept") != "application/json" {
					t.Fatal("lookup included account state or omitted its response format", request.Header)
				}
				deadline, bounded := request.Context().Deadline()
				if !bounded || time.Until(deadline) <= 0 || time.Until(deadline) > 8*time.Second {
					t.Fatal("request was not bounded", deadline)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header)}, nil
			})
			result, err := getPublicIP(context.Background(), client, func() time.Time { return checked })
			if err != nil || result.Address != tc.want || result.CheckedAt != checked.UnixMilli() || calls != 1 || !body.closed {
				t.Fatal("IP observation or response cleanup was incorrect", result, err, calls, body.closed)
			}
		})
	}
}

func TestPublicIPRejectsUnavailableMalformedAndNonPublicResponses(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		status         int
	}{
		{"service unavailable", "private-response-marker", http.StatusServiceUnavailable},
		{"HTML", "<html>private-response-marker</html>", http.StatusOK},
		{"trailing data", `{"ip":"203.0.113.42"} {"secret":"private-response-marker"}`, http.StatusOK},
		{"oversized", `{"ip":"203.0.113.42"}` + strings.Repeat(" ", publicIPBodyLimit*2), http.StatusOK},
		{"no address", `{}`, http.StatusOK},
		{"wrong type", `{"ip":42}`, http.StatusOK},
		{"null address", `{"ip":null}`, http.StatusOK},
		{"hostname", `{"ip":"private-response-marker.example"}`, http.StatusOK},
		{"address with port", `{"ip":"203.0.113.42:443"}`, http.StatusOK},
		{"CIDR", `{"ip":"203.0.113.42/24"}`, http.StatusOK},
		{"IPv4 private", `{"ip":"192.168.1.2"}`, http.StatusOK},
		{"IPv4 loopback", `{"ip":"127.0.0.1"}`, http.StatusOK},
		{"IPv4 link local", `{"ip":"169.254.1.2"}`, http.StatusOK},
		{"IPv4 unspecified", `{"ip":"0.0.0.0"}`, http.StatusOK},
		{"IPv6 private", `{"ip":"fd00::42"}`, http.StatusOK},
		{"IPv6 loopback", `{"ip":"::1"}`, http.StatusOK},
		{"IPv6 multicast", `{"ip":"ff02::1"}`, http.StatusOK},
		{"IPv6 zone", `{"ip":"2001:db8::42%eth0"}`, http.StatusOK},
		{"mapped private IPv4", `{"ip":"::ffff:10.0.0.1"}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &publicIPBody{Reader: strings.NewReader(tc.response)}
			client := publicIPTestClient(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Body: body, Header: make(http.Header)}, nil
			})
			result, err := getPublicIP(context.Background(), client, time.Now)
			if err == nil || result != (PublicIP{}) || !body.closed || strings.Contains(err.Error(), "private-response-marker") {
				t.Fatal("bad response leaked content, produced an address, or retained its body", result, err, body.closed)
			}
			if body.read > publicIPBodyLimit+1 {
				t.Fatal("lookup consumed an unbounded response", body.read)
			}
		})
	}
}

func TestPublicIPFailureAndRedirectDoNotExposeContentOrFollowAnotherHost(t *testing.T) {
	client := publicIPTestClient(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("private-transport-marker")
	})
	if result, err := getPublicIP(context.Background(), client, time.Now); err == nil || result != (PublicIP{}) || strings.Contains(err.Error(), "private-transport-marker") {
		t.Fatal(result, err)
	}
	calls := 0
	body := &publicIPBody{Reader: strings.NewReader("private-response-marker")}
	client = publicIPTestClient(func(request *http.Request) (*http.Response, error) {
		calls++
		if calls != 1 || request.URL.Host != "api64.ipify.org" {
			t.Fatal("lookup followed a redirect", calls, request.URL)
		}
		return &http.Response{StatusCode: http.StatusFound, Body: body, Header: http.Header{"Location": []string{"https://another-host.invalid/ip"}}}, nil
	})
	result, err := getPublicIP(context.Background(), client, time.Now)
	if err == nil || result != (PublicIP{}) || calls != 1 || !body.closed || strings.Contains(err.Error(), "private-response-marker") {
		t.Fatal("redirect became an IP observation or leaked its response", result, err, calls, body.closed)
	}
}

func TestPublicIPHonorsCancellationAndCallerDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := GetPublicIP(ctx); !errors.Is(err, context.Canceled) || result != (PublicIP{}) {
		t.Fatal("already-cancelled lookup did not stop before public transport", result, err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	client := publicIPTestClient(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	result, err := getPublicIP(ctx, client, time.Now)
	if !errors.Is(err, context.DeadlineExceeded) || result != (PublicIP{}) {
		t.Fatal("lookup outlived its caller or returned a stale observation", result, err)
	}
}

func TestPublicIPRefreshUsesANewObservation(t *testing.T) {
	addresses := []string{"203.0.113.42", "2001:db8::42"}
	calls := 0
	client := publicIPTestClient(func(*http.Request) (*http.Response, error) {
		address := addresses[calls]
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ip":"` + address + `"}`)), Header: make(http.Header)}, nil
	})
	checked := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, address := range addresses {
		result, err := getPublicIP(context.Background(), client, func() time.Time { return checked })
		if err != nil || result.Address != address || result.CheckedAt != checked.UnixMilli() {
			t.Fatal("refresh reused a previous address or timestamp", result, err)
		}
		checked = checked.Add(time.Minute)
	}
	if calls != len(addresses) {
		t.Fatal("refresh did not query again", calls)
	}
}
