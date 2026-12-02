package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

func TestSMTPOTPRequiresTLSBeforeAuthenticating(t *testing.T) {
	for _, offerTLS := range []bool{true, false} {
		name := "rejects an unencrypted peer"
		if offerTLS {
			name = "authenticates and delivers after STARTTLS"
		}
		t.Run(name, func(t *testing.T) {
			certSource := httptest.NewTLSServer(nil)
			certificate := certSource.TLS.Certificates[0]
			roots := x509.NewCertPool()
			roots.AddCert(certSource.Certificate())
			certSource.Close()

			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			if err := listener.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- serveSMTPTestPeer(listener, certificate, offerTLS) }()

			sender, err := newSMTPOTPProvider(config.ProvidersConfig{
				SMTPHost: "127.0.0.1", SMTPPort: listener.Addr().(*net.TCPAddr).Port,
				SMTPFrom: "oneroute@example.test", SMTPUser: "test-user", SMTPPassword: "test-pass",
			})
			if err != nil {
				t.Fatal(err)
			}
			sender.tlsConfig.RootCAs = roots
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err = sender.SendOTP(ctx, providers.OTPMessage{
				Channel: "correo", Destination: "pasajero@example.test", Code: "137049", ExpiresIn: 10 * time.Minute,
			})
			if (err == nil) != offerTLS {
				t.Errorf("resultado de envío con STARTTLS=%t: %v", offerTLS, err)
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

func serveSMTPTestPeer(listener net.Listener, certificate tls.Certificate, offerTLS bool) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	peer := textproto.NewConn(conn)
	command := func(prefix, response string) error {
		line, err := peer.ReadLine()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, prefix) {
			return fmt.Errorf("comando SMTP inesperado al esperar %s", strings.Fields(prefix)[0])
		}
		return peer.PrintfLine("%s", response)
	}
	if err := peer.PrintfLine("220 example.test ESMTP"); err != nil {
		return err
	}
	if !offerTLS {
		if err := command("EHLO ", "250-example.test\r\n250 AUTH PLAIN"); err != nil {
			return err
		}
		if err := command("STARTTLS", "454 TLS unavailable"); err != nil {
			return err
		}
		if _, err := peer.ReadLine(); err == nil {
			return fmt.Errorf("el cliente continuó una conexión SMTP sin TLS")
		}
		return nil
	}
	if err := command("EHLO ", "250-example.test\r\n250 STARTTLS"); err != nil {
		return err
	}
	if err := command("STARTTLS", "220 proceed"); err != nil {
		return err
	}
	peer = textproto.NewConn(tls.Server(conn, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}))
	for _, step := range []struct{ prefix, response string }{
		{"EHLO ", "250-example.test\r\n250 AUTH PLAIN"},
		{"AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00test-user\x00test-pass")), "235 authenticated"},
		{"MAIL FROM:<oneroute@example.test>", "250 ok"},
		{"RCPT TO:<pasajero@example.test>", "250 ok"},
		{"DATA", "354 enter message"},
	} {
		if err := command(step.prefix, step.response); err != nil {
			return err
		}
	}
	message, err := peer.ReadDotBytes()
	if err != nil {
		return err
	}
	if !strings.Contains(string(message), "137049\nValido por: 10 minutos.") {
		return fmt.Errorf("el correo no incluye un código con la vigencia esperada")
	}
	if err := peer.PrintfLine("250 accepted"); err != nil {
		return err
	}
	return command("QUIT", "221 closing")
}
