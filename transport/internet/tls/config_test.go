package tls_test

import (
	"bytes"
	gotls "crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/protocol/tls/cert"
	"github.com/xtls/xray-core/transport/internet"
	. "github.com/xtls/xray-core/transport/internet/tls"
)

func TestCertificateIssuing(t *testing.T) {
	ct, _ := cert.MustGenerate(nil, cert.Authority(true), cert.KeyUsage(x509.KeyUsageCertSign))
	certificate := ParseCertificate(ct)
	certificate.Usage = Certificate_AUTHORITY_ISSUE

	c := &Config{
		Certificate: []*Certificate{
			certificate,
		},
	}

	tlsConfig := c.GetTLSConfig()
	xrayCert, err := tlsConfig.GetCertificate(&gotls.ClientHelloInfo{
		ServerName: "www.example.com",
	})
	common.Must(err)

	x509Cert, err := x509.ParseCertificate(xrayCert.Certificate[0])
	common.Must(err)
	if !x509Cert.NotAfter.After(time.Now()) {
		t.Error("NotAfter: ", x509Cert.NotAfter)
	}
}

func TestExpiredCertificate(t *testing.T) {
	caCert, _ := cert.MustGenerate(nil, cert.Authority(true), cert.KeyUsage(x509.KeyUsageCertSign))
	expiredCert, _ := cert.MustGenerate(caCert, cert.NotAfter(time.Now().Add(time.Minute*-2)), cert.CommonName("www.example.com"), cert.DNSNames("www.example.com"))

	certificate := ParseCertificate(caCert)
	certificate.Usage = Certificate_AUTHORITY_ISSUE

	certificate2 := ParseCertificate(expiredCert)

	c := &Config{
		Certificate: []*Certificate{
			certificate,
			certificate2,
		},
	}

	tlsConfig := c.GetTLSConfig()
	xrayCert, err := tlsConfig.GetCertificate(&gotls.ClientHelloInfo{
		ServerName: "www.example.com",
	})
	common.Must(err)

	x509Cert, err := x509.ParseCertificate(xrayCert.Certificate[0])
	common.Must(err)
	if !x509Cert.NotAfter.After(time.Now()) {
		t.Error("NotAfter: ", x509Cert.NotAfter)
	}
}

func TestInsecureCertificates(t *testing.T) {
	c := &Config{}

	tlsConfig := c.GetTLSConfig()
	if len(tlsConfig.CipherSuites) > 0 {
		t.Fatal("Unexpected tls cipher suites list: ", tlsConfig.CipherSuites)
	}
}

func BenchmarkCertificateIssuing(b *testing.B) {
	ct, _ := cert.MustGenerate(nil, cert.Authority(true), cert.KeyUsage(x509.KeyUsageCertSign))
	certificate := ParseCertificate(ct)
	certificate.Usage = Certificate_AUTHORITY_ISSUE

	c := &Config{
		Certificate: []*Certificate{
			certificate,
		},
	}

	tlsConfig := c.GetTLSConfig()
	lenCerts := len(tlsConfig.Certificates)

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, _ = tlsConfig.GetCertificate(&gotls.ClientHelloInfo{
			ServerName: "www.example.com",
		})
		delete(tlsConfig.NameToCertificate, "www.example.com")
		tlsConfig.Certificates = tlsConfig.Certificates[:lenCerts]
	}
}

func TestServerCertificateReload(t *testing.T) {
	initial, _ := cert.MustGenerate(nil, cert.DNSNames("before.test"))
	rotated, _ := cert.MustGenerate(nil, cert.DNSNames("after.test"))
	entry := ParseCertificate(initial)
	initialPEM, _ := initial.ToPEM()
	replacement, key := rotated.ToPEM()
	dir := t.TempDir()
	entry.CertificatePath = filepath.Join(dir, "server.pem")
	entry.KeyPath = filepath.Join(dir, "server.key")
	entry.OcspStapling = 1 // one-second refresh; synthetic certificates have no OCSP URL
	if err := os.WriteFile(entry.CertificatePath, entry.Certificate, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry.KeyPath, entry.Key, 0600); err != nil {
		t.Fatal(err)
	}
	config := &Config{Certificate: []*Certificate{entry}, RejectUnknownSni: true}
	first, second := config.GetTLSConfig(), config.GetTLSConfig()
	before := &gotls.ClientHelloInfo{ServerName: "before.test"}
	after := &gotls.ClientHelloInfo{ServerName: "after.test"}
	old, err := first.GetCertificate(before)
	if err != nil {
		t.Fatal(err)
	}
	// A non-atomic file replacement must not displace a working pair.
	if err := os.WriteFile(entry.CertificatePath, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(1250 * time.Millisecond)
	for time.Now().Before(until) {
		for _, cfg := range []*gotls.Config{first, second} {
			if _, err := cfg.GetCertificate(before); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Millisecond * 10)
	}
	if err := os.WriteFile(entry.KeyPath, key, 0600); err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []*gotls.Config{first, second} {
		deadline := time.Now().Add(5 * time.Second)
		for {
			pair, err := cfg.GetCertificate(after)
			if err == nil && bytes.Equal(pair.Certificate[0], rotated.Certificate) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("new certificate was not published")
			}
			time.Sleep(time.Millisecond * 10)
		}
		if _, err := cfg.GetCertificate(before); err == nil {
			t.Fatal("old SNI still accepted")
		}
	}
	if !bytes.Equal(old.Certificate[0], initial.Certificate) || !bytes.Equal(entry.Certificate, initialPEM) {
		t.Fatal("reload changed a previously returned handshake certificate or the input configuration")
	}
}

func TestECHCacheKeyStableAcrossDistinctSocketConfigs(t *testing.T) {
	so1 := &internet.SocketConfig{Mark: 42, Interface: "eth0"}
	so2 := &internet.SocketConfig{Mark: 42, Interface: "eth0"}
	so3 := &internet.SocketConfig{Mark: 99, Interface: "eth0"}

	k1 := ECHCacheKey("1.1.1.1:53", "example.com", so1)
	k2 := ECHCacheKey("1.1.1.1:53", "example.com", so2)
	k3 := ECHCacheKey("1.1.1.1:53", "example.com", so3)

	if k1 != k2 {
		t.Fatalf("identical SocketConfig pointers produced different keys: %q vs %q", k1, k2)
	}
	if k1 == k3 {
		t.Fatalf("distinct SocketConfig values collided: %q", k1)
	}
}
