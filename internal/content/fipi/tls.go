package fipi

import (
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"fmt"
	"sync"
)

// Промежуточный сертификат GlobalSign GCC R3 DV TLS CA 2020.
//
// Серверы fipi.ru отдают только листовой сертификат без промежуточного,
// поэтому стандартный пул доверия не может построить цепочку. Сертификат
// опубликован в Authority Information Access листового сертификата:
// http://secure.globalsign.com/cacert/gsgccr3dvtlsca2020.crt
//
//go:embed certs/globalsign-gcc-r3-dv-tls-ca-2020.pem
var fipiIntermediateCA []byte

var (
	rootCAsOnce sync.Once
	rootCAs     *x509.CertPool
	rootCAsErr  error
)

// defaultTLSConfig собирает TLS-конфигурацию с системными корневыми
// сертификатами и промежуточным сертификатом источника.
func defaultTLSConfig() (*tls.Config, error) {
	rootCAsOnce.Do(func() {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(fipiIntermediateCA) {
			rootCAsErr = fmt.Errorf("добавить сертификат источника в пул доверия")
			return
		}
		rootCAs = pool
	})
	if rootCAsErr != nil {
		return nil, rootCAsErr
	}

	return &tls.Config{RootCAs: rootCAs, MinVersion: tls.VersionTLS12}, nil
}
