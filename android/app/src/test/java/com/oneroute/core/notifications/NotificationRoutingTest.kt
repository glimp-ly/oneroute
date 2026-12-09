package com.oneroute.core.notifications

import com.oneroute.core.navigation.Route
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class NotificationRoutingTest {
    private val target = "11111111-1111-4111-8111-111111111111"
    private val recipient = "22222222-2222-4222-8222-222222222222"

    @Test
    fun preservesReservationAndTicketIdsForExistingScreens() {
        assertEquals(Route.RideChat(target), NotificationPayload(NotificationType.NEW_MESSAGE, target).destination()?.route())
        assertEquals(Route.SupportTicketChat(target), NotificationPayload(NotificationType.TICKET_REPLY, target).destination()?.route())
    }

    @Test
    fun allElevenTypesResolveAndKeepTheirTarget() {
        assertEquals(11, NotificationType.entries.size)
        NotificationType.entries.forEach { kind ->
            val destination = NotificationDestination.parse(kind.wireValue, target, recipient)
            assertEquals(target, destination?.targetId)
            assertEquals(recipient, destination?.recipientUserId)
            assertTrue(destination?.route() != null)
        }
        assertFalse(NotificationType.PROFILE_UPDATED.channel.headsUp)
        assertTrue(NotificationType.ROUTE_JOINED.channel.headsUp)
    }

    @Test
    fun backendDataKeepsStableIdAndCannotTriggerDeviceOnlyAlerts() {
        val data = mapOf(
            "type" to "ticket_reply",
            "target_id" to target,
            "recipient_user_id" to recipient,
            "event_id" to "ticket-response-event-7"
        )
        val mapped = RemoteNotificationData.decode(data)
        assertEquals("ticket-response-event-7", mapped?.eventId)
        assertEquals(NotificationType.TICKET_REPLY.title, mapped?.title)
        assertEquals(Route.SupportTicketChat(target), mapped?.destination()?.route())
        assertNull(RemoteNotificationData.decode(data + ("type" to "emergency_pending")))
        assertNull(RemoteNotificationData.decode(data - "event_id"))
    }

    @Test
    fun unknownTypesAndMalformedTargetsAreIgnored() {
        assertNull(NotificationDestination.parse("unsupported", target, null))
        assertNull(NotificationDestination.parse(NotificationType.TICKET_REPLY.wireValue, "../me", null))
        assertNull(NotificationDestination.parse(NotificationType.TICKET_REPLY.wireValue, target, "another-account"))
    }
}
