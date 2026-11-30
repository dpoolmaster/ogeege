package fipi

import (
	"crypto/tls"
	"net/http"
	"testing"
)

func TestDefaultTLSConfigIncludesSourceCA(t *testing.T) {
	config, err := defaultTLSConfig()
	if err != nil {
		t.Fatalf("собрать TLS-конфигурацию: %v", err)
	}
	if config.RootCAs == nil {
		t.Fatal("пул корневых сертификатов не задан")
	}
	if config.MinVersion != tls.VersionTLS12 {
		t.Fatalf("минимальная версия TLS = %d, ожидалась %d", config.MinVersion, tls.VersionTLS12)
	}
}

func TestNewClientUsesSourceTLSConfig(t *testing.T) {
	client := NewClient(Options{})

	transport, ok := client.http.Transport.(*http.Transport)
	if !ok || transport == nil {
		t.Fatal("транспорт клиента не настроен")
	}
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.RootCAs == nil {
		t.Fatal("TLS-конфигурация источника не применена")
	}
}
