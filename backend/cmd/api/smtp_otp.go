package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
)

const smtpOTPTimeout = 8 * time.Second

type smtpOTPProvider struct {
	addr      string
	from      string
	auth      smtp.Auth
	tlsConfig *tls.Config
}

var _ providers.OTPProvider = (*smtpOTPProvider)(nil)

func newSMTPOTPProvider(cfg config.ProvidersConfig) (*smtpOTPProvider, error) {
	host := strings.TrimSpace(cfg.SMTPHost)
	if host == "" || (strings.ContainsAny(host, " \t\r\n/:") && net.ParseIP(host) == nil) {
		return nil, errors.New("SMTP_HOST debe ser un host sin puerto")
	}
	if cfg.SMTPPort < 1 || cfg.SMTPPort > 65535 || cfg.SMTPPort == 465 || cfg.SMTPPort == 2465 {
		return nil, errors.New("SMTP_PORT debe ser un puerto STARTTLS, por ejemplo 587")
	}
	from := strings.TrimSpace(cfg.SMTPFrom)
	if !isSMTPAddress(from) {
		return nil, errors.New("SMTP_FROM debe ser una dirección de correo sin nombre visible")
	}
	if strings.TrimSpace(cfg.SMTPUser) == "" || strings.TrimSpace(cfg.SMTPPassword) == "" {
		return nil, errors.New("SMTP_USER y SMTP_PASSWORD son requeridos para OTP_PROVIDER=smtp")
	}
	return &smtpOTPProvider{
		addr:      net.JoinHostPort(host, strconv.Itoa(cfg.SMTPPort)),
		from:      from,
		auth:      smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPassword, host),
		tlsConfig: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host},
	}, nil
}

func (p *smtpOTPProvider) SendOTP(ctx context.Context, msg providers.OTPMessage) error {
	if msg.Channel != "correo" {
		return &httpx.AppError{
			Status: http.StatusServiceUnavailable, Code: "SERVICE_UNAVAILABLE",
			Message: "El envío de códigos por este canal no está disponible.",
		}
	}
	if !isSMTPAddress(msg.Destination) || len(msg.Code) != 6 || strings.Trim(msg.Code, "0123456789") != "" {
		return httpx.BadRequest("Datos de envío del código inválidos.")
	}

	sendCtx, cancel := context.WithTimeout(ctx, smtpOTPTimeout)
	defer cancel()
	if err := p.send(sendCtx, msg); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &httpx.AppError{
			Status: http.StatusServiceUnavailable, Code: "SERVICE_UNAVAILABLE",
			Message: "No se pudo enviar el código por correo.", Cause: err,
		}
	}
	return nil
}

func (p *smtpOTPProvider) send(ctx context.Context, msg providers.OTPMessage) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return errors.New("conexión SMTP fallida")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return errors.New("no se pudo fijar el límite de tiempo SMTP")
		}
	}

	client, err := smtp.NewClient(conn, p.tlsConfig.ServerName)
	if err != nil {
		return errors.New("inicio de sesión SMTP fallido")
	}
	if err := client.StartTLS(p.tlsConfig); err != nil {
		return errors.New("STARTTLS SMTP fallido")
	}
	if err := client.Auth(p.auth); err != nil {
		return errors.New("autenticación SMTP fallida")
	}
	if err := client.Mail(p.from); err != nil {
		return errors.New("remitente SMTP rechazado")
	}
	if err := client.Rcpt(msg.Destination); err != nil {
		return errors.New("destinatario SMTP rechazado")
	}
	writer, err := client.Data()
	if err != nil {
		return errors.New("SMTP rechazó el envío")
	}
	if _, err := fmt.Fprintf(writer,
		"From: %s\r\nTo: %s\r\nSubject: Codigo de verificacion OneRoute\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nTu codigo de verificacion OneRoute es: %s\r\nValido por: %d minutos.\r\n",
		p.from, msg.Destination, msg.Code, max(1, int(msg.ExpiresIn.Minutes())),
	); err != nil {
		return errors.New("escritura del mensaje SMTP fallida")
	}
	if err := writer.Close(); err != nil {
		return errors.New("SMTP no confirmó la entrega")
	}
	// DATA ya fue aceptado. Un error en QUIT no debe provocar un reenvío.
	_ = client.Quit()
	return nil
}

func isSMTPAddress(value string) bool {
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && !strings.ContainsAny(value, "\r\n")
}
