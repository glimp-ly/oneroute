package com.oneroute.data.remote.messaging

import com.google.gson.JsonParser
import com.oneroute.core.network.WsEventEnvelope
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ChatNotificationEventTest {
    @Test
    fun acceptsIncomingMessagesOnlyFromSubscribedReservation() {
        val reservation = "11111111-1111-4111-8111-111111111111"
        val sender = "22222222-2222-4222-8222-222222222222"
        val receiver = "33333333-3333-4333-8333-333333333333"
        val message = "44444444-4444-4444-8444-444444444444"
        val room = "reservation:$reservation"
        val event = WsEventEnvelope("chat.message_new", room, JsonParser.parseString(
            """{"id":"$message","remitente_id":"$sender","contenido":"Mensaje privado"}"""
        ))

        val notification = event.toChatNotification(receiver, setOf(room))
        assertEquals(reservation, notification?.targetId)
        assertEquals(message, notification?.eventId)
        assertNull(event.toChatNotification(sender, setOf(room)))
        assertNull(event.toChatNotification(receiver, emptySet()))
    }
}
