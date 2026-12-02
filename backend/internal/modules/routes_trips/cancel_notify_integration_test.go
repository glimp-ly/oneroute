//go:build integration

package routestrips

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// reembolsoRegistrado es una llamada a CreditPassengerRefund.
type reembolsoRegistrado struct {
	pasajeroID uuid.UUID
	refTipo    string
	refID      uuid.UUID
	monto      float64
	enTx       bool
}

// walletSpy registra los reembolsos que routes_trips pide a payments_wallets.
type walletSpy struct {
	contracts.WalletPort
	reembolsos []reembolsoRegistrado
	fallarEn   int // 1-based: la llamada numero fallarEn devuelve error; 0 = nunca
}

func (w *walletSpy) HasSufficientCommissionBalance(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

func (w *walletSpy) CreditPassengerRefund(_ context.Context, tx pgx.Tx, userID uuid.UUID, refType string, refID uuid.UUID, amount float64, _ string) error {
	w.reembolsos = append(w.reembolsos, reembolsoRegistrado{
		pasajeroID: userID, refTipo: refType, refID: refID, monto: amount, enTx: tx != nil,
	})
	if w.fallarEn > 0 && len(w.reembolsos) == w.fallarEn {
		return errors.New("billetera no disponible")
	}
	return nil
}

// notifierSpy registra las notificaciones que routes_trips pide a messaging_safety_support.
type notifierSpy struct {
	contracts.NotificationPort
	mu     sync.Mutex
	avisos []contracts.NotifyCmd
	fallar bool
}

func (n *notifierSpy) Notify(_ context.Context, cmd contracts.NotifyCmd) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.avisos = append(n.avisos, cmd)
	if n.fallar {
		return errors.New("push no disponible")
	}
	return nil
}

func (n *notifierSpy) enviados() []contracts.NotifyCmd {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]contracts.NotifyCmd(nil), n.avisos...)
}

// tresReservasCanceladas simula lo que devuelve search_bookings: dos reservas
// pagadas en digital y una en efectivo.
func tresReservasCanceladas() []contracts.CancelledBookingInfo {
	return []contracts.CancelledBookingInfo{
		{ReservaID: uuid.New(), PasajeroID: uuid.New(), PagoID: uuid.New(), PrecioTotal: 16.00, WasPaidDigital: true},
		{ReservaID: uuid.New(), PasajeroID: uuid.New(), PagoID: uuid.New(), PrecioTotal: 8.00, WasPaidDigital: true},
		{ReservaID: uuid.New(), PasajeroID: uuid.New(), PrecioTotal: 12.00, WasPaidDigital: false},
	}
}

func estadoDelViaje(t *testing.T, ctx context.Context, svc *Service, viajeID uuid.UUID) string {
	t.Helper()
	var estado string
	if err := svc.pool.QueryRow(ctx, `SELECT estado FROM viaje WHERE id = $1`, viajeID).Scan(&estado); err != nil {
		t.Fatalf("no se pudo leer el estado del viaje: %v", err)
	}
	return estado
}

const motivoDePrueba = "Se averio el vehiculo camino al punto de recogida"

// Escenario 1: reembolso al 100 % solo de lo pagado en digital, dentro de la
// transaccion, y aviso a todos los pasajeros afectados.
func TestCancelTripReembolsaLoDigitalYAvisaATodos(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	reservas := tresReservasCanceladas()
	wallet := &walletSpy{}
	notifier := &notifierSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing:      geo.NewMockRoutingProvider(),
		Wallet:       wallet,
		Booking:      &stubBooking{canceladas: reservas},
		Notification: notifier,
	})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	out, err := svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{Motivo: motivoDePrueba})
	if err != nil {
		t.Fatalf("CancelTrip devolvio error: %v", err)
	}

	if len(wallet.reembolsos) != 2 {
		t.Fatalf("reembolsos = %d, se esperaban 2 (solo las reservas pagadas en digital)", len(wallet.reembolsos))
	}

	casos := []struct {
		nombre  string
		reserva contracts.CancelledBookingInfo
		got     reembolsoRegistrado
	}{
		{"reserva digital de S/ 16.00", reservas[0], wallet.reembolsos[0]},
		{"reserva digital de S/ 8.00", reservas[1], wallet.reembolsos[1]},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if c.got.pasajeroID != c.reserva.PasajeroID {
				t.Errorf("pasajero = %v, se esperaba %v", c.got.pasajeroID, c.reserva.PasajeroID)
			}
			if c.got.monto != c.reserva.PrecioTotal {
				t.Errorf("monto = S/ %.2f, se esperaba el 100 %% (S/ %.2f)", c.got.monto, c.reserva.PrecioTotal)
			}
			if c.got.refTipo != "reserva" || c.got.refID != c.reserva.ReservaID {
				t.Errorf("referencia = %s/%v, se esperaba reserva/%v", c.got.refTipo, c.got.refID, c.reserva.ReservaID)
			}
			if !c.got.enTx {
				t.Error("el reembolso debe ocurrir dentro de la transaccion de cancelacion")
			}
		})
	}

	avisos := notifier.enviados()
	if len(avisos) != 3 {
		t.Fatalf("avisos = %d, se esperaban 3 (todos los pasajeros afectados)", len(avisos))
	}
	for _, aviso := range avisos {
		if aviso.Category != "reserva" || aviso.Priority != "alta" || !aviso.SendPush {
			t.Errorf("aviso = categoria %q prioridad %q push %v, se esperaba reserva/alta/push",
				aviso.Category, aviso.Priority, aviso.SendPush)
		}
	}

	if out.ReservasCanceladas != 3 {
		t.Errorf("reservas_canceladas = %d, se esperaban 3", out.ReservasCanceladas)
	}
	if out.ReembolsosProcesados != 2 {
		t.Errorf("reembolsos_procesados = %d, se esperaban 2", out.ReembolsosProcesados)
	}
	if out.MontoReembolsado != 24.00 {
		t.Errorf("monto_reembolsado = S/ %.2f, se esperaba S/ 24.00", out.MontoReembolsado)
	}
}

// Escenario 2: si un reembolso falla, nada se aplica.
func TestCancelTripRevierteSiFallaUnReembolso(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	notifier := &notifierSpy{}
	svc := NewService(NewRepository(pool), Dependencies{
		Routing:      geo.NewMockRoutingProvider(),
		Wallet:       &walletSpy{fallarEn: 2},
		Booking:      &stubBooking{canceladas: tresReservasCanceladas()},
		Notification: notifier,
	})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{Motivo: motivoDePrueba}); err == nil {
		t.Fatal("se esperaba el error del reembolso")
	}
	if estado := estadoDelViaje(t, ctx, svc, viajeID); estado != "publicado" {
		t.Errorf("estado = %q: la cancelacion debio revertirse", estado)
	}
	if len(notifier.enviados()) != 0 {
		t.Error("no debe avisarse a nadie de una cancelacion que se revirtio")
	}
}

// Escenario 3: sin el modulo de reservas no se cancela a medias.
func TestCancelTripSinModuloDeReservasNoCancelaAMedias(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(),
		Wallet:  &walletSpy{},
	})

	viaje := viajePublicado(t, svc, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{Motivo: motivoDePrueba}); err == nil {
		t.Fatal("sin BookingPort la cancelacion debe fallar, no dejar reservas activas")
	}
	if estado := estadoDelViaje(t, ctx, svc, viajeID); estado != "publicado" {
		t.Errorf("estado = %q: el viaje no debio cancelarse sin cancelar sus reservas", estado)
	}
}

// Escenario 4: nunca se cancela una reserva pagada sin poder reembolsarla.
func TestCancelTripSinModuloDePagosNoCancelaSinReembolsar(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	// El viaje se publica con un servicio que si tiene billetera...
	publicador := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(),
		Wallet:  &walletSpy{},
	})
	viaje := viajePublicado(t, publicador, pool, conductorID)
	viajeID := uuid.MustParse(viaje.ID)

	// ...y se intenta cancelar con uno sin billetera.
	svc := NewService(NewRepository(pool), Dependencies{
		Routing: geo.NewMockRoutingProvider(),
		Booking: &stubBooking{canceladas: tresReservasCanceladas()},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := svc.CancelTrip(ctx, conductorID, viajeID, CancelTripRequest{Motivo: motivoDePrueba}); err == nil {
		t.Fatal("con reservas pagadas en digital y sin WalletPort la cancelacion debe fallar")
	}
	if estado := estadoDelViaje(t, ctx, svc, viajeID); estado != "publicado" {
		t.Errorf("estado = %q: no debio cancelarse sin reembolsar", estado)
	}
}

// Escenario 5: aceptar avisa al pasajero, y un push caido no deshace la reserva.
func TestAcceptRequestAvisaAlPasajero(t *testing.T) {
	casos := []struct {
		nombre    string
		pushFalla bool
	}{
		{"push disponible", false},
		{"push caido no revierte la aceptacion", true},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			pool := newTestPool(t)
			conductorID := uuid.MustParse(conductorSeedID)
			liberarViajeActivo(t, pool, conductorID)

			notifier := &notifierSpy{fallar: caso.pushFalla}
			svc := NewService(NewRepository(pool), Dependencies{
				Routing:      geo.NewMockRoutingProvider(),
				Wallet:       &walletSpy{},
				Booking:      &bookingSpy{},
				Notification: notifier,
			})

			viaje := viajePublicado(t, svc, pool, conductorID)
			solicitudID := solicitudDePrueba(t, pool, uuid.MustParse(viaje.ID), 60)

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			out, err := svc.AcceptRequest(ctx, conductorID, solicitudID)
			if err != nil {
				t.Fatalf("la aceptacion no debe fallar por el push: %v", err)
			}
			if out.Estado != "esperando_pasajero" {
				t.Errorf("estado = %q, se esperaba esperando_pasajero", out.Estado)
			}

			avisos := notifier.enviados()
			if len(avisos) != 1 {
				t.Fatalf("avisos = %d, se esperaba 1 al pasajero", len(avisos))
			}
			aviso := avisos[0]
			if aviso.UserID != uuid.MustParse(pasajeroSeedID) {
				t.Errorf("destinatario = %v, se esperaba el pasajero %s", aviso.UserID, pasajeroSeedID)
			}
			if aviso.Category != "reserva" || aviso.Priority != "alta" || !aviso.SendPush {
				t.Errorf("aviso = categoria %q prioridad %q push %v, se esperaba reserva/alta/push",
					aviso.Category, aviso.Priority, aviso.SendPush)
			}
			if aviso.Data["reserva_id"] != out.ReservaID {
				t.Errorf("data.reserva_id = %v, se esperaba %s", aviso.Data["reserva_id"], out.ReservaID)
			}
		})
	}
}
