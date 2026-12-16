package com.oneroute.data.remote.payments

import com.google.gson.Gson
import com.oneroute.core.network.ApiResult
import com.oneroute.data.model.PaymentKind
import com.oneroute.data.model.WalletType
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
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
    fun getWallets_parsesCommissionWalletRateAndMinimumBalance() = runTest {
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
                            "id": "w-com",
                            "tipo": "comisiones",
                            "saldo": 25.00,
                            "moneda": "PEN",
                            "permite_saldo_negativo": true,
                            "activa": true
                          }
                        ],
                        "porcentaje_comision": 5.0,
                        "saldo_minimo_comisiones": 1.0
                      }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.getWallets()
        assertTrue(result is ApiResult.Success)
        val data = (result as ApiResult.Success).data
        assertEquals(1, data.billeteras.size)
        assertEquals("comisiones", data.billeteras[0].tipo)
        assertEquals(25.00, data.billeteras[0].saldo, 0.001)
        assertEquals("PEN", data.billeteras[0].moneda)
        assertTrue(data.billeteras[0].permiteSaldoNegativo)
        assertTrue(data.billeteras[0].activa)
        assertEquals(5.0, data.porcentajeComision, 0.001)
        assertEquals(1.0, data.saldoMinimoComisiones, 0.001)

        val recorded = server.takeRequest()
        assertEquals("GET", recorded.method)
        assertEquals("/api/v1/wallets", recorded.path)
    }

    @Test
    fun getMovements_parsesComisionesLedgerAndMapsDirection() = runTest {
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
                          "billetera_id": "w-com",
                          "tipo_billetera": "comisiones",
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
                          "billetera_id": "w-com",
                          "tipo_billetera": "comisiones",
                          "tipo": "comision",
                          "direccion": "salida",
                          "monto": 1.25,
                          "saldo_anterior": 50.00,
                          "saldo_nuevo": 48.75,
                          "descripcion": "",
                          "created_at": "2026-12-07T12:00:00-05:00"
                        }
                      ],
                      "meta": { "page": 1, "limit": 50, "total": 2 }
                    }
                    """.trimIndent()
                )
        )

        val result = repository.getMovements()
        assertTrue(result is ApiResult.Success)
        val movements = (result as ApiResult.Success).data
        assertEquals(2, movements.size)

        val creditTx = repository.toWalletTransaction(movements[0])
        assertEquals(WalletType.COMISIONES, creditTx.walletType)
        assertEquals(50.00, creditTx.amount, 0.001)
        assertEquals("Recarga Yape", creditTx.title)
        assertEquals("Disponible", creditTx.statusLabel)

        val debitTx = repository.toWalletTransaction(movements[1])
        assertEquals(WalletType.COMISIONES, debitTx.walletType)
        assertEquals(-1.25, debitTx.amount, 0.001)
        assertEquals("Comision por viaje", debitTx.title)
        assertEquals("Debitado", debitTx.statusLabel)

        val recorded = server.takeRequest()
        assertEquals("GET", recorded.method)
        assertEquals("/api/v1/wallets/comisiones/movements?page=1&limit=50", recorded.path)
    }

    @Test
    fun rechargeWallet_sendsComisionesTypeAndProveedorAndParsesResponse() = runTest {
        server.enqueue(
            MockResponse()
                .setResponseCode(201)
                .setBody(
                    """
                    {
                      "success": true,
                      "data": {
                        "id": "rec-100",
                        "billetera_id": "w-com",
                        "tipo_billetera": "comisiones",
                        "monto": 60.00,
                        "estado": "completada",
                        "proveedor": "yape",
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
            monto = 60.0,
            proveedor = "yape",
            clientEventId = "11111111-1111-1111-1111-111111111111"
        )
        assertTrue(result is ApiResult.Success)
        val dto = (result as ApiResult.Success).data
        assertEquals("rec-100", dto.id)
        assertEquals("comisiones", dto.tipoBilletera)
        assertEquals("yape", dto.proveedor)
        assertEquals(60.0, dto.monto, 0.001)

        val recorded = server.takeRequest()
        assertEquals("POST", recorded.method)
        assertEquals("/api/v1/wallets/recharges", recorded.path)
        val body = recorded.body.readUtf8()
        assertTrue(body.contains("\"tipo\":\"comisiones\""))
        assertTrue(body.contains("\"monto\":60.0"))
        assertTrue(body.contains("\"proveedor\":\"yape\""))
        assertTrue(body.contains("\"client_event_id\":\"11111111-1111-1111-1111-111111111111\""))
    }

    @Test
    fun paymentKind_fromWireAndLabelForWire_mapAllSupportedMethodsAndFallback() {
        assertEquals(PaymentKind.EFECTIVO, PaymentKind.fromWire("efectivo"))
        assertEquals(PaymentKind.YAPE, PaymentKind.fromWire("yape"))
        assertEquals(PaymentKind.PLIN, PaymentKind.fromWire("plin"))
        assertEquals(PaymentKind.BIM, PaymentKind.fromWire("bim"))
        assertEquals(PaymentKind.OTROS, PaymentKind.fromWire("otros"))
        assertEquals(PaymentKind.YAPE, PaymentKind.fromWire(" Yape "))
        assertEquals(PaymentKind.EFECTIVO, PaymentKind.fromWire(null))
        assertEquals(PaymentKind.EFECTIVO, PaymentKind.fromWire(""))
        assertEquals(PaymentKind.EFECTIVO, PaymentKind.fromWire("tarjeta_desconocida"))

        assertEquals("Efectivo", PaymentKind.labelForWire("efectivo"))
        assertEquals("Yape", PaymentKind.labelForWire("yape"))
        assertEquals("Plin", PaymentKind.labelForWire("plin"))
        assertEquals("Bim", PaymentKind.labelForWire("bim"))
        assertEquals("Otros", PaymentKind.labelForWire("otros"))
        assertEquals("Efectivo", PaymentKind.labelForWire("desconocido"))
        assertEquals("Efectivo", PaymentKind.labelForWire(null))
    }
}
