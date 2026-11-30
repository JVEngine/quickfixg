package quickfix

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeCert(t *testing.T, dir string) (cert, key string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(k)
	cert, key = filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	return
}

func TestTLSAcceptorInitiator(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeCert(t, dir)
	ss, err := ParseSettings(strings.NewReader(cfgText + "SocketUseSSL=Y\nSocketCertFile=" + cert + "\nSocketKeyFile=" + key + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	sapp := newApp()
	acc, err := NewAcceptor(sapp, ss)
	if err != nil {
		t.Fatal(err)
	}
	acc.Start()
	defer acc.Stop()
	cs, err := ParseSettings(strings.NewReader(`
[DEFAULT]
BeginString=FIX.4.4
SocketUseSSL=Y
SocketCAFile=` + cert + `
[SESSION]
ConnectionType=initiator
SenderCompID=CLI
TargetCompID=SRV
SocketConnectHost=127.0.0.1
SocketConnectPort=` + portOf(acc) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	capp := newApp()
	ini, err := NewInitiator(capp, cs)
	if err != nil {
		t.Fatal(err)
	}
	ini.Start()
	defer ini.Stop()
	wait(t, capp.logon)
	wait(t, sapp.logon)
}

func TestTLSAcceptorRequiresCert(t *testing.T) {
	ss, _ := ParseSettings(strings.NewReader(cfgText + "SocketUseSSL=Y\n"))
	if _, err := ss.Configs(); err == nil {
		t.Fatal("expected error")
	}
}
