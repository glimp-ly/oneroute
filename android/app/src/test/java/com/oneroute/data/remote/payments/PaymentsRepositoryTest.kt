package com.oneroute.data.remote.payments

import com.google.gson.Gson
import com.oneroute.core.network.ApiResult
import com.oneroute.data.model.WalletType
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory

class PaymentsRepositoryTest {
    private lateinit var server: MockWebServer
    private lateinit var repository: PaymentsRepository

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        val gson = Gson()
        val retrofit = Retrofit.Builder()
            .baseUrl(server.url("/api/v1/"))
            .addConverterFactory(GsonConverterFactory.create(gson))
            .build()
        repository = PaymentsRepository(
            api = retrofit.create(PaymentsApi::class.java),
            gson = gson
        )
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun getWallets_parsesAllThreeWalletsAndRetainedCredits() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": {
                        "billeteras": [
                          {
                            "id": "w-pas",
                            "tipo": "pasajero",
                            "saldo": 42.50,
                            "moneda": "PEN",
                            "permite_saldo_negativo": false,
                            "activa": true
                          },
                          {
                            "id": "w-gan",
                            "tipo": "ganancias",
                            "saldo": 180.00,
                            "moneda": "PEN",
                            "permite_saldo_negativo": false,
                            "activa": true
                          },
                          {
                            "id": "w-com",
                            "tipo": "comisiones",
                            "saldo": 25.00,
                            "moneda": "PEN",
                            "permite_saldo_negativo": true,
                            "activa": true
                          }
                        ],
                        "creditos_retenidos": [
                          {
                            "reembolso_id": "rem-1",
                            "pago_id": "pag-1",
                            "reserva_id": "res-1",
                            "monto": 15.00,
                            "estado": "retenido_24h",
                            "motivo": "Reduccion de asientos",
                            "disponible_at": "2026-12-08T10:00:00-05:00",
                            "created_at": "2026-12-07T10:00:00-05:00"
                          }
                        ]
                      }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.getWallets()
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals(3, data.billeteras.size)
        assertEquals("pasajero", data.billeteras[0].tipo)
        assertEquals(42.50, data.billeteras[0].saldo, 0.001)
        assertEquals("PEN", data.billeteras[0].moneda)
        assertTrue(data.billeteras[2].permiteSaldoNegativo)
        assertEquals(1, data.creditosRetenidos.size)
        assertEquals("rem-1", data.creditosRetenidos[0].reembolsoId)
        assertEquals(15.00, data.creditosRetenidos[0].monto, 0.001)

        val recorded = server.takeRequest()
        assertEquals("GET", recorded.method)
        assertEquals("/api/v1/wallets", recorded.path)
    }

    @Test
    fun getMovements_parsesPasajeroLedgerAndMapsDirection() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": [
                        {
                          "id": "mov-1",
                          "billetera_id": "w-pas",
                          "tipo_billetera": "pasajero",
                          "tipo": "recarga",
                          "direccion": "entrada",
                          "monto": 50.00,
                          "saldo_anterior": 0.00,
                          "saldo_nuevo": 50.00,
                          "referencia_tipo": "recarga",
                          "referencia_id": "rec-1",
                          "descripcion": "Recarga Yape",
                          "created_at": "2026-12-07T11:30:00-05:00"
                        },
                        {
                          "id": "mov-2",
                          "billetera_id": "w-pas",
                          "tipo_billetera": "pasajero",
                          "tipo": "pago_viaje",
                          "direccion": "salida",
                          "monto": 12.50,
                          "saldo_anterior": 50.00,
                          "saldo_nuevo": 37.50,
                          "descripcion": "Pago reserva Miraflores",
                          "created_at": "2026-12-07T12:00:00-05:00"
                        }
                      ],
                      "meta": { "page": 1, "limit": 50, "total": 2 }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.getMovements("pasajero")
        assertTrue(result is ApiResult.Success)
        val movements = (result as ApiResult.Success).data
        assertEquals(2, movements.size)

        val creditTx = repository.toWalletTransaction(movements[0])
        assertEquals(WalletType.PASAJERO, creditTx.walletType)
        assertEquals(50.00, creditTx.amount, 0.001)

        val debitTx = repository.toWalletTransaction(movements[1])
        assertEquals(-12.50, debitTx.amount, 0.001)
        assertEquals("Debitado", debitTx.statusLabel)

        val recorded = server.takeRequest()
        assertEquals("GET", recorded.method)
        assertEquals("/api/v1/wallets/pasajero/movements?page=1&limit=50", recorded.path)
    }

    @Test
    fun rechargeWallet_sendsExactSnakeCaseBodyAndParsesResponse() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(201)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": {
                        "id": "rec-100",
                        "billetera_id": "w-pas",
                        "tipo_billetera": "pasajero",
                        "monto": 60.00,
                        "estado": "completada",
                        "proveedor": "yape_mock",
                        "referencia_externa": "MOCK-REC-1",
                        "client_event_id": "11111111-1111-1111-1111-111111111111",
                        "solicitado_at": "2026-12-07T12:00:00-05:00",
                        "completado_at": "2026-12-07T12:00:01-05:00"
                      }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.rechargeWallet(
            tipo = "pasajero",
            monto = 60.0,
            proveedor = "yape_mock",
            clientEventId = "11111111-1111-1111-1111-111111111111"
        )
        assertTrue(result is ApiResult.Success)
        val dto = (result as ApiResult.Success).data
        assertEquals("rec-100", dto.id)
        assertEquals("pasajero", dto.tipoBilletera)
        assertEquals(60.0, dto.monto, 0.001)

        val recorded = server.takeRequest()
        assertEquals("POST", recorded.method)
        assertEquals("/api/v1/wallets/recharges", recorded.path)
        val body = recorded.body.readUtf8()
        assertTrue(body.contains("\"tipo\":\"pasajero\""))
        assertTrue(body.contains("\"monto\":60.0"))
        assertTrue(body.contains("\"client_event_id\":\"11111111-1111-1111-1111-111111111111\""))
    }

    @Test
    fun withdrawEarnings_sendsExactSnakeCaseBodyAndParsesResponse() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(201)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": {
                        "id": "ret-200",
                        "billetera_id": "w-gan",
                        "monto": 95.50,
                        "metodo_retiro": "cci",
                        "entidad_financiera": "BCP",
                        "cuenta_enmascarada": "002-****-4109",
                        "referencia_externa": "PAYOUT-1",
                        "estado": "completado",
                        "solicitado_at": "2026-12-07T12:10:00-05:00",
                        "procesado_at": "2026-12-07T12:10:02-05:00"
                      }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.withdrawEarnings(
            monto = 95.50,
            metodoRetiro = "cci",
            entidadFinanciera = "BCP",
            cuentaEnmascarada = "002-****-4109"
        )
        assertTrue(result is ApiResult.Success)
        val dto = (result as ApiResult.Success).data
        assertEquals("ret-200", dto.id)
        assertEquals("cci", dto.metodoRetiro)
        assertEquals("BCP", dto.entidadFinanciera)
        assertEquals("002-****-4109", dto.cuentaEnmascarada)

        val recorded = server.takeRequest()
        assertEquals("POST", recorded.method)
        assertEquals("/api/v1/wallets/withdrawals", recorded.path)
        val body = recorded.body.readUtf8()
        assertTrue(body.contains("\"metodo_retiro\":\"cci\""))
        assertTrue(body.contains("\"entidad_financiera\":\"BCP\""))
        assertTrue(body.contains("\"cuenta_enmascarada\":\"002-****-4109\""))
    }

    @Test
    fun validatePromotion_sendsCodigoAndMontoAndParsesDiscount() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": {
                        "promocion_id": "promo-1",
                        "codigo": "LIMA10",
                        "nombre": "Descuento Lima 10%",
                        "tipo": "porcentaje",
                        "valor": 10.0,
                        "descuento": 2.50,
                        "monto_final": 22.50,
                        "moneda": "PEN",
                        "usos_restantes": 4
                      }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.validatePromotion(codigo = "lima10", monto = 25.0)
        assertTrue(result is ApiResult.Success)
        val dto = (result as ApiResult.Success).data
        assertEquals("promo-1", dto.promocionId)
        assertEquals("LIMA10", dto.codigo)
        assertEquals(2.50, dto.descuento, 0.001)
        assertEquals(22.50, dto.montoFinal, 0.001)
        assertEquals("PEN", dto.moneda)
        assertEquals(4, dto.usosRestantes)

        val recorded = server.takeRequest()
        assertEquals("POST", recorded.method)
        assertEquals("/api/v1/promotions/validate", recorded.path)
        val body = recorded.body.readUtf8()
        assertTrue(body.contains("\"codigo\":\"LIMA10\""))
        assertTrue(body.contains("\"monto\":25.0"))
        assertFalse(body.contains("reserva_id"))
    }
}
