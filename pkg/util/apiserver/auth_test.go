// Copyright Contributors to Agones a Series of LF Projects, LLC.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package apiserver

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
)

func testLogger() *logrus.Entry {
	return logrus.NewEntry(logrus.New())
}

// generateTestCA returns a self-signed CA certificate and its PEM encoding.
func generateTestCA(t *testing.T, cn string) (*x509.Certificate, *rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// generateTestClientCert returns a client certificate signed by the given CA.
func generateTestClientCert(t *testing.T, ca *x509.Certificate, caKey *rsa.PrivateKey, cn string, notAfter time.Time) (*x509.Certificate, tls.Certificate) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
		Leaf:        cert,
	}
}

// generateTestServerCert returns a server certificate signed by the given CA.
func generateTestServerCert(t *testing.T, ca *x509.Certificate, caKey *rsa.PrivateKey) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	require.NoError(t, err)
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	}
}

func requestHeaderConfigMap(caPEM []byte, allowedNames []string) *corev1.ConfigMap {
	names, err := json.Marshal(allowedNames)
	if err != nil {
		panic(err)
	}
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      requestHeaderAuthConfigMap,
			Namespace: requestHeaderAuthNamespace,
		},
		Data: map[string]string{
			requestHeaderClientCAKey:     string(caPEM),
			requestHeaderAllowedNamesKey: string(names),
		},
	}
}

func requestWithClientCert(cert *x509.Certificate) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/apis/allocation.agones.dev/v1/namespaces/default/gameserverallocations", nil)
	if cert != nil {
		req.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	}
	return req
}

func TestRequestHeaderAuthenticatorNoCALoaded(t *testing.T) {
	t.Parallel()
	auth := NewRequestHeaderAuthenticator(testLogger())
	ca, caKey, _ := generateTestCA(t, "test-ca")
	clientCert, _ := generateTestClientCert(t, ca, caKey, "system:auth-proxy", time.Now().Add(time.Hour))
	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(clientCert))
	require.NoError(t, err)
	assert.False(t, ok, "no CA loaded, so nothing should authenticate")
}

func TestRequestHeaderAuthenticatorUpdateFromConfigMap(t *testing.T) {
	t.Parallel()
	ca, caKey, caPEM := generateTestCA(t, "test-ca")
	proxyCert, _ := generateTestClientCert(t, ca, caKey, "system:auth-proxy", time.Now().Add(time.Hour))
	otherCert, _ := generateTestClientCert(t, ca, caKey, "someone-else", time.Now().Add(time.Hour))

	auth := NewRequestHeaderAuthenticator(testLogger())

	// Missing CA key is an error, and the authenticator stays unloaded.
	err := auth.UpdateFromConfigMap(&corev1.ConfigMap{Data: map[string]string{}})
	require.Error(t, err)
	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(proxyCert))
	require.NoError(t, err)
	assert.False(t, ok)

	// Bad PEM is an error, and the authenticator stays unloaded.
	err = auth.UpdateFromConfigMap(&corev1.ConfigMap{Data: map[string]string{requestHeaderClientCAKey: "not a pem"}})
	require.Error(t, err)

	// Bad allowed-names JSON is an error, and the authenticator stays unloaded.
	err = auth.UpdateFromConfigMap(&corev1.ConfigMap{Data: map[string]string{
		requestHeaderClientCAKey:     string(caPEM),
		requestHeaderAllowedNamesKey: "not json",
	}})
	require.Error(t, err)

	// Valid ConfigMap loads; only the allowed common name authenticates.
	err = auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"}))
	require.NoError(t, err)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(proxyCert))
	require.NoError(t, err)
	assert.True(t, ok)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(otherCert))
	require.Error(t, err)
	assert.False(t, ok, "common name is not in the allowed list")

	// No allowed-names key means any certificate verified against the CA is allowed.
	err = auth.UpdateFromConfigMap(&corev1.ConfigMap{Data: map[string]string{requestHeaderClientCAKey: string(caPEM)}})
	require.NoError(t, err)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(otherCert))
	require.NoError(t, err)
	assert.True(t, ok)

	// A bad update keeps the previous configuration.
	err = auth.UpdateFromConfigMap(&corev1.ConfigMap{Data: map[string]string{requestHeaderClientCAKey: "not a pem"}})
	require.Error(t, err)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(proxyCert))
	require.NoError(t, err)
	assert.True(t, ok, "previous CA must be kept after a failed update")

	// No client certificate, and no TLS at all, do not authenticate.
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(nil))
	require.NoError(t, err)
	assert.False(t, ok)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.TLS = nil
	_, ok, err = auth.AuthenticateRequest(req)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestRequestHeaderAuthenticatorUnknownCAAndExpired(t *testing.T) {
	t.Parallel()
	ca, caKey, caPEM := generateTestCA(t, "test-ca")
	otherCA, otherCAKey, _ := generateTestCA(t, "other-ca")
	foreignCert, _ := generateTestClientCert(t, otherCA, otherCAKey, "system:auth-proxy", time.Now().Add(time.Hour))
	expiredCert, _ := generateTestClientCert(t, ca, caKey, "system:auth-proxy", time.Now().Add(-time.Hour))

	auth := NewRequestHeaderAuthenticator(testLogger())
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})))

	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(foreignCert))
	require.Error(t, err)
	assert.False(t, ok, "certificate from an unknown CA must not authenticate")

	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(expiredCert))
	require.Error(t, err)
	assert.False(t, ok, "expired certificate must not authenticate")
}

func TestRequestHeaderAuthenticatorRotation(t *testing.T) {
	t.Parallel()
	ca1, ca1Key, ca1PEM := generateTestCA(t, "ca-one")
	cert1, _ := generateTestClientCert(t, ca1, ca1Key, "system:auth-proxy", time.Now().Add(time.Hour))
	ca2, ca2Key, ca2PEM := generateTestCA(t, "ca-two")
	cert2, _ := generateTestClientCert(t, ca2, ca2Key, "system:auth-proxy", time.Now().Add(time.Hour))

	auth := NewRequestHeaderAuthenticator(testLogger())
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(ca1PEM, []string{"system:auth-proxy"})))
	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(cert1))
	require.NoError(t, err)
	assert.True(t, ok)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert2))
	require.Error(t, err)
	assert.False(t, ok)

	// Rotate to a bundle containing both CAs (as Kubernetes publishes during
	// rotation): both certificates authenticate, with no restart.
	bundle := append(append([]byte{}, ca1PEM...), ca2PEM...)
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(bundle, []string{"system:auth-proxy"})))
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert1))
	require.NoError(t, err)
	assert.True(t, ok)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert2))
	require.NoError(t, err)
	assert.True(t, ok)

	// Rotate fully to the new CA: only the new certificate authenticates.
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(ca2PEM, []string{"system:auth-proxy"})))
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert2))
	require.NoError(t, err)
	assert.True(t, ok)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert1))
	require.Error(t, err)
	assert.False(t, ok)
}

// TestRequestHeaderAuthenticatorCNLessCert checks that a valid proxy
// certificate without a Common Name authenticates when
// requestheader-allowed-names is empty, matching Kubernetes' proxy
// verifier, but not when an allowed-names list is configured.
func TestRequestHeaderAuthenticatorCNLessCert(t *testing.T) {
	t.Parallel()
	ca, caKey, caPEM := generateTestCA(t, "test-ca")
	cnLessCert, _ := generateTestClientCert(t, ca, caKey, "", time.Now().Add(time.Hour))

	auth := NewRequestHeaderAuthenticator(testLogger())
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{})))
	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(cnLessCert))
	require.NoError(t, err)
	assert.True(t, ok, "CN-less proxy certificate must authenticate with an empty allowed-names list")

	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})))
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cnLessCert))
	require.Error(t, err)
	assert.False(t, ok, "CN-less proxy certificate is not in the allowed list")
}

// TestRequestHeaderAuthenticatorCorruptBundleKeepsPreviousCA checks that a
// rotation bundle holding a corrupt certificate alongside a valid new CA is
// rejected as a whole, keeping the previous CA, instead of silently
// dropping the corrupt entry and replacing the working pool.
func TestRequestHeaderAuthenticatorCorruptBundleKeepsPreviousCA(t *testing.T) {
	t.Parallel()
	ca1, ca1Key, ca1PEM := generateTestCA(t, "ca-one")
	cert1, _ := generateTestClientCert(t, ca1, ca1Key, "system:auth-proxy", time.Now().Add(time.Hour))
	ca2, ca2Key, ca2PEM := generateTestCA(t, "ca-two")
	cert2, _ := generateTestClientCert(t, ca2, ca2Key, "system:auth-proxy", time.Now().Add(time.Hour))

	auth := NewRequestHeaderAuthenticator(testLogger())
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(ca1PEM, []string{"system:auth-proxy"})))

	corrupt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not a certificate")})
	bundle := append(append([]byte{}, corrupt...), ca2PEM...)
	err := auth.UpdateFromConfigMap(requestHeaderConfigMap(bundle, []string{"system:auth-proxy"}))
	require.Error(t, err)

	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(cert1))
	require.NoError(t, err)
	assert.True(t, ok, "previous CA must be kept after a corrupt bundle update")
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert2))
	require.Error(t, err)
	assert.False(t, ok, "new CA from a corrupt bundle must not be applied")
}

func TestRequestHeaderAuthenticatorLoadAndWatch(t *testing.T) {
	t.Parallel()
	ca, caKey, caPEM := generateTestCA(t, "test-ca")
	proxyCert, _ := generateTestClientCert(t, ca, caKey, "system:auth-proxy", time.Now().Add(time.Hour))

	ctx := context.Background()
	cm := requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})
	kubeClient := fake.NewSimpleClientset(cm)

	auth := NewRequestHeaderAuthenticator(testLogger())
	require.NoError(t, auth.Load(ctx, kubeClient))
	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(proxyCert))
	require.NoError(t, err)
	assert.True(t, ok)

	// Loading when the ConfigMap does not exist is an error.
	missing := NewRequestHeaderAuthenticator(testLogger())
	err = missing.Load(ctx, fake.NewSimpleClientset())
	require.Error(t, err)

	// Updates delivered through the watch are applied without a restart.
	ca2, ca2Key, ca2PEM := generateTestCA(t, "ca-two")
	cert2, _ := generateTestClientCert(t, ca2, ca2Key, "system:auth-proxy", time.Now().Add(time.Hour))
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	auth.Watch(watchCtx, kubeClient, 0)
	updated := requestHeaderConfigMap(ca2PEM, []string{"system:auth-proxy"})
	updated.ResourceVersion = "2"
	_, err = kubeClient.CoreV1().ConfigMaps(requestHeaderAuthNamespace).Update(ctx, updated, metav1.UpdateOptions{})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, ok, err := auth.AuthenticateRequest(requestWithClientCert(cert2))
		return err == nil && ok
	}, 5*time.Second, 100*time.Millisecond, "rotated CA from the watch was not applied")

	// The watch must be scoped to the one ConfigMap in kube-system, matching
	// the extension-apiserver-authentication-reader RoleBinding: a
	// cluster-wide ConfigMap list/watch would be Forbidden in a real cluster.
	var scopedList bool
	for _, action := range kubeClient.Actions() {
		list, ok := action.(ktesting.ListAction)
		if !ok || list.GetResource().Resource != "configmaps" {
			continue
		}
		assert.Equal(t, requestHeaderAuthNamespace, list.GetNamespace())
		assert.Equal(t, "metadata.name="+requestHeaderAuthConfigMap, list.GetListRestrictions().Fields.String())
		scopedList = true
	}
	assert.True(t, scopedList, "expected a scoped ConfigMap list from the watch")
}

// TestRequestHeaderAuthenticatorIgnoresOtherConfigMaps checks that the
// ConfigMap event handler only applies the
// extension-apiserver-authentication ConfigMap in kube-system: any other
// ConfigMap, even one carrying a valid CA, must not change authentication.
func TestRequestHeaderAuthenticatorIgnoresOtherConfigMaps(t *testing.T) {
	t.Parallel()
	ca, caKey, caPEM := generateTestCA(t, "test-ca")
	proxyCert, _ := generateTestClientCert(t, ca, caKey, "system:auth-proxy", time.Now().Add(time.Hour))
	ca2, ca2Key, ca2PEM := generateTestCA(t, "ca-two")
	cert2, _ := generateTestClientCert(t, ca2, ca2Key, "system:auth-proxy", time.Now().Add(time.Hour))

	auth := NewRequestHeaderAuthenticator(testLogger())
	require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})))
	_, ok, err := auth.AuthenticateRequest(requestWithClientCert(proxyCert))
	require.NoError(t, err)
	assert.True(t, ok)

	// Same name, wrong namespace: ignored.
	otherNamespace := requestHeaderConfigMap(ca2PEM, []string{"system:auth-proxy"})
	otherNamespace.Namespace = "other-namespace"
	auth.handleConfigMapEvent(otherNamespace)

	// Right namespace, wrong name: ignored.
	otherName := requestHeaderConfigMap(ca2PEM, []string{"system:auth-proxy"})
	otherName.Name = "some-other-config"
	auth.handleConfigMapEvent(otherName)

	// Neither changed the CA: the original certificate still authenticates,
	// and the other CA still does not.
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(proxyCert))
	require.NoError(t, err)
	assert.True(t, ok)
	_, ok, err = auth.AuthenticateRequest(requestWithClientCert(cert2))
	require.Error(t, err)
	assert.False(t, ok)
}

// TestIsRequestHeaderAuthConfigMapDeleted checks that a deleted
// extension-apiserver-authentication ConfigMap, delivered by the informer
// wrapped in DeletedFinalStateUnknown, is still recognised.
func TestIsRequestHeaderAuthConfigMapDeleted(t *testing.T) {
	t.Parallel()

	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Namespace: requestHeaderAuthNamespace,
		Name:      requestHeaderAuthConfigMap,
	}}
	assert.True(t, isRequestHeaderAuthConfigMap(cache.DeletedFinalStateUnknown{Key: "kube-system/extension-apiserver-authentication", Obj: cm}))

	other := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Namespace: requestHeaderAuthNamespace,
		Name:      "some-other-config",
	}}
	assert.False(t, isRequestHeaderAuthConfigMap(cache.DeletedFinalStateUnknown{Key: "kube-system/some-other-config", Obj: other}))
	assert.False(t, isRequestHeaderAuthConfigMap(cache.DeletedFinalStateUnknown{Key: "kube-system/extension-apiserver-authentication", Obj: "not-a-configmap"}))
}

func TestAPIServerResourceHandlerRequestHeaderAuth(t *testing.T) {
	t.Parallel()
	ca, caKey, caPEM := generateTestCA(t, "test-ca")
	_, proxyPair := generateTestClientCert(t, ca, caKey, "system:auth-proxy", time.Now().Add(time.Hour))
	serverCert := generateTestServerCert(t, ca, caKey)

	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(caPEM))

	start := func(t *testing.T, auth *RequestHeaderAuthenticator) (*httptest.Server, string, *bool) {
		t.Helper()
		mux := http.NewServeMux()
		api := NewAPIServer(mux)
		if auth != nil {
			api.SetRequestHeaderAuthenticator(auth)
		}
		handled := new(bool)
		api.AddAPIResource(gv.String(), resource, func(_ http.ResponseWriter, _ *http.Request, _ string) error {
			*handled = true
			return nil
		})
		ts := httptest.NewUnstartedServer(mux)
		ts.TLS = &tls.Config{
			Certificates: []tls.Certificate{serverCert},
			ClientAuth:   tls.RequestClientCert,
		}
		ts.StartTLS()
		t.Cleanup(ts.Close)
		return ts, ts.URL + "/apis/allocation.agones.dev/v1/namespaces/default/gameserverallocations", handled
	}

	t.Run("no authenticator, no client cert", func(t *testing.T) {
		ts, path, handled := start(t, nil)
		resp, err := ts.Client().Get(path)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())
		assert.True(t, *handled)
	})

	t.Run("authenticator, no client cert", func(t *testing.T) {
		auth := NewRequestHeaderAuthenticator(testLogger())
		require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})))
		ts, path, handled := start(t, auth)
		resp, err := ts.Client().Get(path)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.NoError(t, resp.Body.Close())
		assert.False(t, *handled)
	})

	t.Run("authenticator, valid client cert", func(t *testing.T) {
		auth := NewRequestHeaderAuthenticator(testLogger())
		require.NoError(t, auth.UpdateFromConfigMap(requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})))
		_, path, handled := start(t, auth)
		client := &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					RootCAs:      pool,
					Certificates: []tls.Certificate{proxyPair},
				},
			},
		}
		resp, err := client.Get(path)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.NoError(t, resp.Body.Close())
		assert.True(t, *handled)
	})
}

type rejectionHook struct{ rejected chan struct{} }

func (h *rejectionHook) Levels() []logrus.Level { return []logrus.Level{logrus.ErrorLevel} }
func (h *rejectionHook) Fire(e *logrus.Entry) error {
	if e.Message == "could not update requestheader authentication from ConfigMap, keeping the previous CA" {
		select {
		case h.rejected <- struct{}{}:
		default:
		}
	}
	return nil
}

// TestAPIServerResourceHandlerTLSWatchRotation exercises the authenticated
// resource handler over real TLS connections while the requestheader CA is
// rotated through the ConfigMap watch: old CA, then an old+new bundle, then
// the new CA alone. Requests that should succeed keep succeeding throughout,
// on both reused and fresh connections, and a malformed update afterwards
// leaves the rotated CA usable. Run with -race to check the concurrent
// request/update paths.
func TestAPIServerResourceHandlerTLSWatchRotation(t *testing.T) {
	t.Parallel()
	oldCA, oldCAKey, oldCAPEM := generateTestCA(t, "ca-old")
	_, oldPair := generateTestClientCert(t, oldCA, oldCAKey, "system:auth-proxy", time.Now().Add(time.Hour))
	newCA, newCAKey, newCAPEM := generateTestCA(t, "ca-new")
	_, newPair := generateTestClientCert(t, newCA, newCAKey, "system:auth-proxy", time.Now().Add(time.Hour))
	serverCert := generateTestServerCert(t, oldCA, oldCAKey)

	ctx := t.Context()
	kubeClient := fake.NewSimpleClientset(requestHeaderConfigMap(oldCAPEM, []string{"system:auth-proxy"}))
	// Capture the watcher's rejection log so the malformed-update phase can
	// wait until the event was actually processed.
	rejected := make(chan struct{}, 1)
	logger := logrus.New()
	logger.AddHook(&rejectionHook{rejected: rejected})
	auth := NewRequestHeaderAuthenticator(logrus.NewEntry(logger))
	require.NoError(t, auth.Load(ctx, kubeClient))
	auth.Watch(ctx, kubeClient, 0)
	require.Eventually(t, func() bool {
		for _, action := range kubeClient.Actions() {
			if action.GetVerb() == "watch" && action.GetResource().Resource == "configmaps" {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond, "ConfigMap watch was not established")

	mux := http.NewServeMux()
	api := NewAPIServer(mux)
	api.SetRequestHeaderAuthenticator(auth)
	api.AddAPIResource(gv.String(), resource, func(_ http.ResponseWriter, _ *http.Request, _ string) error {
		return nil
	})
	ts := httptest.NewUnstartedServer(mux)
	ts.TLS = &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequestClientCert,
	}
	ts.StartTLS()
	defer ts.Close()
	path := ts.URL + "/apis/allocation.agones.dev/v1/namespaces/default/gameserverallocations"

	serverPool := x509.NewCertPool()
	require.True(t, serverPool.AppendCertsFromPEM(oldCAPEM))
	newClient := func(pair tls.Certificate, freshConnections bool) *http.Client {
		return &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				DisableKeepAlives: freshConnections,
				TLSClientConfig: &tls.Config{
					RootCAs:      serverPool,
					Certificates: []tls.Certificate{pair},
				},
			},
		}
	}
	// Index 0 is the old certificate, 1 is the new one; each has a
	// keep-alive client (reused connections) and a fresh-connection client.
	clients := [2][2]*http.Client{
		{newClient(oldPair, false), newClient(oldPair, true)},
		{newClient(newPair, false), newClient(newPair, true)},
	}
	// get also reports whether the connection was actually reused, per
	// httptrace, rather than relying on the client's keep-alive setting
	// (a keep-alive client's first request is fresh too).
	get := func(client *http.Client) (int, bool, error) {
		var reused atomic.Bool
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return 0, false, err
		}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) },
		}))
		resp, err := client.Do(req)
		if err != nil {
			return 0, reused.Load(), err
		}
		defer func() { _ = resp.Body.Close() }()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, reused.Load(), nil
	}
	requireStatus := func(client *http.Client, want int) {
		t.Helper()
		status, _, err := get(client)
		require.NoError(t, err)
		require.Equal(t, want, status)
	}
	eventuallyStatus := func(client *http.Client, want int, msg string) {
		t.Helper()
		require.Eventually(t, func() bool {
			status, _, err := get(client)
			return err == nil && status == want
		}, 5*time.Second, 20*time.Millisecond, msg)
	}
	updateConfigMap := func(caPEM []byte, resourceVersion string) {
		t.Helper()
		cm := requestHeaderConfigMap(caPEM, []string{"system:auth-proxy"})
		cm.ResourceVersion = resourceVersion
		_, err := kubeClient.CoreV1().ConfigMaps(requestHeaderAuthNamespace).Update(ctx, cm, metav1.UpdateOptions{})
		require.NoError(t, err)
	}

	// Concurrent workers. certMode selects which certificate they present:
	// 0 = old only, 1 = alternate old/new, 2 = new only. Every request they
	// send is expected to succeed in the phase it is sent.
	var certMode atomic.Int32
	// phaseMu makes mode switches atomic with request starts: a worker
	// holds the read lock for the whole request, so switching mode waits
	// for in-flight requests from the previous phase to finish. Without
	// it, a worker could pick the old certificate just before the final
	// rotation lands and fail through no fault of the rotation.
	var phaseMu sync.RWMutex
	setCertMode := func(mode int32) {
		phaseMu.Lock()
		certMode.Store(mode)
		phaseMu.Unlock()
	}
	// successes counts successful worker requests by phase, certificate
	// (0 = old, 1 = new) and actual connection reuse (0 = fresh, 1 = reused).
	var successes [3][2][2]atomic.Int64
	phaseTotal := func(phase int32) int64 {
		var total int64
		for cert := range 2 {
			for connection := range 2 {
				total += successes[phase][cert][connection].Load()
			}
		}
		return total
	}
	errs := make(chan error, 64)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				phaseMu.RLock()
				cert := 0
				mode := certMode.Load()
				switch mode {
				case 1:
					cert = (i + n) % 2
				case 2:
					cert = 1
				}
				status, reused, err := get(clients[cert][n%2])
				if err == nil && status == http.StatusOK {
					connection := 0 // fresh
					if reused {
						connection = 1
					}
					successes[mode][cert][connection].Add(1)
				}
				phaseMu.RUnlock()
				if err != nil {
					select {
					case errs <- err:
					default:
					}
					return
				}
				if status != http.StatusOK {
					select {
					case errs <- fmt.Errorf("cert %d: got status %d, want 200", cert, status):
					default:
					}
					return
				}
			}
		})
	}
	stopWorkers := func() {
		close(stop)
		wg.Wait()
		select {
		case err := <-errs:
			require.NoError(t, err, "a request expected to succeed during rotation failed")
		default:
		}
		for phase := range successes {
			assert.Positive(t, phaseTotal(int32(phase)), "no successful worker requests in phase %d", phase)
		}
	}

	waitPhase := func(phase int32, msg string) {
		t.Helper()
		before := phaseTotal(phase)
		require.Eventually(t, func() bool { return phaseTotal(phase) > before }, 5*time.Second, 10*time.Millisecond, msg)
	}

	// Old CA only: old certificate succeeds, new one does not yet.
	requireStatus(clients[0][0], http.StatusOK)
	requireStatus(clients[1][0], http.StatusUnauthorized)
	waitPhase(0, "no successful old-CA-phase worker requests")

	// Rotate to the old+new bundle while old-cert requests are in flight.
	bundle := append(append([]byte{}, oldCAPEM...), newCAPEM...)
	updateConfigMap(bundle, "2")
	eventuallyStatus(clients[1][1], http.StatusOK, "new CA from the bundle was not applied by the watch")

	// Overlap: switch between old and new client certificates while
	// requests run concurrently on reused and fresh connections.
	setCertMode(1)
	// Wait for successful overlap requests with both certificates on both
	// actually-fresh and actually-reused connections before moving on.
	for cert := range 2 {
		for connection := range 2 {
			require.Eventually(t, func() bool {
				return successes[1][cert][connection].Load() > 0
			}, 5*time.Second, 10*time.Millisecond,
				"no successful overlap request: cert=%d reused=%t", cert, connection == 1)
		}
	}

	// Finish rotation to the new CA alone, with new-cert requests running.
	setCertMode(2)
	updateConfigMap(newCAPEM, "3")
	eventuallyStatus(clients[0][1], http.StatusUnauthorized, "old CA still accepted after rotation completed")
	waitPhase(2, "no successful new-CA-phase worker requests")
	stopWorkers()

	// A malformed update must leave the rotated (new) CA usable.
	corrupt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not a certificate")})
	updateConfigMap(append(append([]byte{}, corrupt...), oldCAPEM...), "4")
	select {
	case <-rejected:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not process and reject the malformed update")
	}
	requireStatus(clients[0][0], http.StatusUnauthorized)
	requireStatus(clients[1][0], http.StatusOK)
	requireStatus(clients[1][1], http.StatusOK)
}
