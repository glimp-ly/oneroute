package com.oneroute

import com.oneroute.core.components.MainTab
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.navigation.Route
import com.oneroute.data.model.HistoryStatus
import com.oneroute.data.model.RideRequestStatus
import com.oneroute.data.model.TripRole
import com.oneroute.data.model.WalletTransaction
import com.oneroute.data.model.WalletType
import com.oneroute.data.repository.MockRepository
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AppStateTest {
    private val state = AppState()

    @Test
    fun requestAcceptAndConfirm_followsTwoStageHoldFlow() {
        val beforeScheduled = state.scheduledTrips.size
        val seatsBefore = state.availableTrip("at1")!!.seatsLeft

        val req = state.requestTrip("at1", seats = 1)
        assertNotNull(req)
        assertEquals(RideRequestStatus.PENDIENTE, req!!.status)
        // Pendiente aún no consume asientos
        assertEquals(seatsBefore, state.availableTrip("at1")!!.seatsLeft)

        assertTrue(state.acceptRideRequest(req.id))
        assertEquals(RideRequestStatus.ACEPTADA_HOLD, state.rideRequests.first { it.id == req.id }.status)

        val booked = state.confirmHeldRequest(req.id)
        assertNotNull(booked)
        assertEquals(beforeScheduled + 1, state.scheduledTrips.size)
        assertEquals(seatsBefore - 1, state.availableTrip("at1")!!.seatsLeft)
        assertEquals(TripRole.PASSENGER, booked!!.role)
    }

    @Test
    fun autoAcceptTrip_startsDirectlyInHoldAndCancelsOtherRequestsOnConfirm() {
        val manualReq = state.requestTrip("at1", seats = 1)!!
        val autoReq = state.requestTrip("at2", seats = 1)!!

        assertEquals(RideRequestStatus.ACEPTADA_HOLD, autoReq.status)
        assertTrue(autoReq.autoAccepted)

        assertNotNull(state.confirmHeldRequest(autoReq.id))
        assertEquals(RideRequestStatus.CANCELADA, state.rideRequests.first { it.id == manualReq.id }.status)
    }

    @Test
    fun voluntaryCancelBeforeResponse_doesNotConsumeAttempt_andMaxThreeAttemptsEnforced() {
        val r1 = state.requestTrip("at1")!!
        assertTrue(state.cancelPendingRequestByPassenger(r1.id))
        assertEquals(0, state.attemptsUsedForTrip("at1"))

        repeat(3) {
            val r = state.requestTrip("at1")!!
            assertTrue(state.rejectRideRequest(r.id, "Sin cupo"))
        }
        assertEquals(3, state.attemptsUsedForTrip("at1"))
        assertNull(state.requestTrip("at1"))
    }

    @Test
    fun publishDraftTrip_addsDriverTripWithConductorPriceAndResetsDraft() {
        state.updateDraft { it.copy(seats = 2, pricePerSeat = 35) }

        val published = state.publishDraftTrip()

        assertNotNull(published)
        assertEquals(TripRole.DRIVER, published!!.role)
        assertEquals(70, published.price)
        assertTrue(state.scheduledTrips.any { it.id == published.id })
        assertEquals(3, state.tripDraft.seats)
    }

    @Test
    fun commissionWallet_rechargeAndMinBalanceControlPublishEligibility() {
        val commissionBefore = state.commissionWalletBalance
        val txBefore = state.walletTransactions.size
        assertEquals(MockRepository.INITIAL_COMMISSION_BALANCE, commissionBefore, 0.001)
        assertEquals(5.0, state.commissionRatePercent, 0.001)
        assertEquals(1.0, state.minCommissionBalance, 0.001)
        assertTrue(state.canPublishTrip())

        assertFalse(state.rechargeCommissionWallet(0.0))
        assertFalse(state.rechargeCommissionWallet(-10.0))
        assertEquals(commissionBefore, state.commissionWalletBalance, 0.001)
        assertEquals(txBefore, state.walletTransactions.size)

        assertTrue(state.rechargeCommissionWallet(25.0))
        assertEquals(commissionBefore + 25.0, state.commissionWalletBalance, 0.001)
        assertEquals(txBefore + 1, state.walletTransactions.size)
        assertEquals(WalletType.COMISIONES, state.walletTransactions.first().walletType)
        assertEquals(25.0, state.walletTransactions.first().amount, 0.001)

        val remoteTx = listOf(
            WalletTransaction("w-rem-1", "Recarga Yape", "Comisiones", 0.5, "Disponible", WalletType.COMISIONES)
        )
        state.applyRemoteWallets(
            commissions = 0.5,
            ratePercent = 5.0,
            minBalance = 1.0,
            transactions = remoteTx
        )
        assertEquals(0.5, state.commissionWalletBalance, 0.001)
        assertFalse(state.canPublishTrip())
        assertNull(state.publishDraftTrip())

        state.applyRemoteWallets(
            commissions = 1.0,
            ratePercent = 5.0,
            minBalance = 1.0,
            transactions = remoteTx
        )
        assertTrue(state.canPublishTrip())
        assertNotNull(state.publishDraftTrip())

        state.applyRemoteWallets(
            commissions = 1.5,
            ratePercent = 6.0,
            minBalance = 2.0,
            transactions = emptyList()
        )
        assertEquals(6.0, state.commissionRatePercent, 0.001)
        assertEquals(2.0, state.minCommissionBalance, 0.001)
        assertFalse(state.canPublishTrip())
    }

    @Test
    fun directP2p_tripRequestsModificationsAndCancellationsDoNotMutateWallets() {
        val commissionBefore = state.commissionWalletBalance
        val txBefore = state.walletTransactions.size

        assertTrue(state.modifyTripPickup("st1", "Parque Kennedy cdra. 2"))
        assertFalse(state.modifyTripPickup("st1", "Segundo intento"))

        assertTrue(state.modifyTripDestination("st1", "Av. Rivera Navarrete 120", -4))
        assertFalse(state.modifyTripDestination("st1", "Segundo destino", -2))

        val r = state.requestTrip("at1", seats = 2)!!
        state.acceptRideRequest(r.id)
        val booked = state.confirmHeldRequest(r.id)!!
        assertTrue(state.modifyTripSeats(booked.id, 1, paidAlready = true))
        assertEquals(1, state.scheduledTrip(booked.id)!!.seatsCount)
        assertEquals(24, state.scheduledTrip(booked.id)!!.price)

        state.cancelScheduledTrip("st1", "Cambio de planes")
        assertNull(state.scheduledTrip("st1"))
        assertEquals(HistoryStatus.CANCELLED, state.historyTrips.first().status)
        assertNull(state.historyTrips.first().refundNote)

        assertEquals(commissionBefore, state.commissionWalletBalance, 0.001)
        assertEquals(txBefore, state.walletTransactions.size)
    }

    @Test
    fun earlyFinish_noShow_trackingLink_andEmergencyContacts() {
        val link = state.generateTrackingLink("st1")
        assertTrue(link.startsWith("https://"))
        state.revokeTrackingLink("st1")
        assertNull(state.scheduledTrip("st1")!!.trackingShareUrl)

        val commissionBefore = state.commissionWalletBalance
        val txBefore = state.walletTransactions.size
        assertTrue(state.finishTripEarly("st1", "Av. Javier Prado 400", 16))
        assertEquals(16, state.historyTrips.first { it.id == "ht-done-st1" }.amount)
        assertEquals(commissionBefore, state.commissionWalletBalance, 0.001)
        assertEquals(txBefore, state.walletTransactions.size)

        assertTrue(state.declareNoShow("st2", "No llego en 5 min"))
        assertNull(state.scheduledTrip("st2"))

        val contactsBefore = state.emergencyContacts.size
        assertTrue(state.addEmergencyContact("Ana Torres", "Amiga", "+51 912 345 678", true))
        assertEquals(contactsBefore + 1, state.emergencyContacts.size)
        assertEquals("Ana Torres", state.emergencyContacts.first { it.isPrimary }.name)
    }

    @Test
    fun completeActiveTrip_marksHistoryAsRatable() {
        state.completeActiveTrip("st1")

        val done = state.historyTrips.first { it.id == "ht-done-st1" }
        assertTrue(done.canRate)

        state.submitRating("st1", 5, emptySet(), 0, "", false)
        assertFalse(state.historyTrips.first { it.id == "ht-done-st1" }.canRate)
    }

    @Test
    fun sendRideMessage_appendsMessageAndIgnoresBlank() {
        val size = state.conversations.first { it.id == "c1" }.messages.size

        state.sendRideMessage("c1", "   ")
        state.sendRideMessage("c1", "Llego en 2 min")

        val conversation = state.conversations.first { it.id == "c1" }
        assertEquals(size + 1, conversation.messages.size)
        assertEquals("Llego en 2 min", conversation.preview)
        assertEquals(0, conversation.unread)
    }

    @Test
    fun markAllNotificationsRead_clearsUnreadCount() {
        assertTrue(state.unreadNotifications > 0)
        state.markAllNotificationsRead()
        assertEquals(0, state.unreadNotifications)
    }

    @Test
    fun updateGpsSnapshot_keepsLatestPositionAndReliability() {
        state.updateGpsSnapshot(
            tripId = "st1",
            lat = -12.11,
            lng = -77.03,
            fraction = 0.42,
            reliable = true,
            registradoAt = "2026-12-04T15:00:00-05:00"
        )

        val snapshot = state.gpsSnapshot("st1")
        assertNotNull(snapshot)
        assertEquals(-12.11, snapshot!!.lat, 0.0001)
        assertEquals(-77.03, snapshot.lng, 0.0001)
        assertEquals(0.42, snapshot.fraccionAvance, 0.0001)
        assertTrue(snapshot.gpsConfiable)
        assertEquals("2026-12-04T15:00:00-05:00", snapshot.registradoAt)

        state.updateGpsSnapshot("st1", -12.12, -77.04, 1.4, false)
        assertEquals(1.0, state.gpsSnapshot("st1")!!.fraccionAvance, 0.0001)
        assertFalse(state.gpsSnapshot("st1")!!.gpsConfiable)
    }

    @Test
    fun setRemoteTrackingUrlAndStatus_reflectBackendState() {
        state.setRemoteTrackingUrl("st1", "https://oneroute.pe/seguir/remoto")

        assertEquals("https://oneroute.pe/seguir/remoto", state.scheduledTrip("st1")!!.trackingShareUrl)
        assertFalse(state.isDriverBoarded("st1"))

        state.setDriverBoarded("st1")
        state.setRemoteTripStatus("st1", "en_curso")

        assertTrue(state.isDriverBoarded("st1"))
        assertEquals("en_curso", state.remoteTripStatus("st1"))
    }

    @Test
    fun reservationId_isPropagatedToHistoryAndRatingLookup() {
        val remoteTrip = state.scheduledTrip("st1")!!.copy(reservationId = "res-123")
        state.applyRemoteMyBookings(
            scheduledPassengerTrips = listOf(remoteTrip),
            driverTripsToKeep = emptyList(),
            passengerRequests = emptyList(),
            incomingDriverRequestsToKeep = emptyList()
        )

        state.completeActiveTrip("st1")

        val history = state.historyTrips.first { it.reservationId == "res-123" }
        assertEquals("res-123", history.reservationId)
        state.submitRating("res-123", 5, setOf("Puntual"), 0, "", false)
        assertFalse(state.historyTrips.first { it.reservationId == "res-123" }.canRate)
    }

    @Test
    fun toggleDriverMode_switchesActiveRoleAndFiltersScheduledTrips() {
        assertFalse(state.driverModeEnabled)
        assertEquals(TripRole.PASSENGER, state.activeTripRole)
        assertTrue(state.scheduledTripsForActiveRole.all { it.role == TripRole.PASSENGER })

        state.toggleDriverMode(true)
        assertTrue(state.driverModeEnabled)
        assertEquals(TripRole.DRIVER, state.activeTripRole)
        assertTrue(state.scheduledTripsForActiveRole.all { it.role == TripRole.DRIVER })

        state.toggleDriverMode(false)
        assertFalse(state.driverModeEnabled)
        assertEquals(TripRole.PASSENGER, state.activeTripRole)
    }

    @Test
    fun toggleDriverMode_blockedForUnapprovedPassenger_andEnabledAfterApproval() {
        state.applyLoginSession(
            userId = "u-pass-1",
            fullName = "Lucia Quispe",
            email = "lucia@oneroute.pe",
            phone = "+51999111222",
            identityVerified = false,
            driverApproved = false,
            passengerRating = 5.0,
            driverRating = 0.0,
            totalTrips = 0,
            roles = listOf("pasajero")
        )

        assertFalse(state.canUseDriverMode)
        state.toggleDriverMode(true)
        assertFalse(state.driverModeEnabled)
        assertEquals(TripRole.PASSENGER, state.activeTripRole)

        state.applyLoginSession(
            userId = "u-pass-1",
            fullName = "Lucia Quispe",
            email = "lucia@oneroute.pe",
            phone = "+51999111222",
            identityVerified = true,
            driverApproved = true,
            passengerRating = 5.0,
            driverRating = 5.0,
            totalTrips = 0,
            roles = listOf("pasajero", "conductor")
        )

        assertTrue(state.canUseDriverMode)
        state.toggleDriverMode(true)
        assertTrue(state.driverModeEnabled)
        assertEquals(TripRole.DRIVER, state.activeTripRole)
    }

    @Test
    fun skeleton_onlyShowsWhenAuthenticatedLoadingWithoutCache() {
        state.beginSectionLoad(DataSection.HOME_TRIPS)
        assertFalse(state.shouldShowSkeletonFor(DataSection.HOME_TRIPS))

        state.applyLoginSession(
            userId = "u-1",
            fullName = "Lucia Quispe",
            email = "lucia@oneroute.pe",
            phone = "+51999111222",
            identityVerified = false,
            driverApproved = false,
            passengerRating = 5.0,
            driverRating = 0.0,
            totalTrips = 0,
            roles = listOf("pasajero")
        )

        state.beginSectionLoad(DataSection.HOME_TRIPS)
        assertTrue(state.shouldShowSkeletonFor(DataSection.HOME_TRIPS))

        state.finishSectionLoad(DataSection.HOME_TRIPS, markLoaded = true)
        assertFalse(state.shouldShowSkeletonFor(DataSection.HOME_TRIPS))
        assertTrue(state.hasSectionCache(DataSection.HOME_TRIPS))

        // Con cache cargada, refrescar sin forceSkeleton no muestra esqueleto.
        state.beginSectionLoad(DataSection.HOME_TRIPS, forceSkeleton = false)
        assertFalse(state.shouldShowSkeletonFor(DataSection.HOME_TRIPS))
        state.finishSectionLoad(DataSection.HOME_TRIPS, markLoaded = true)

        // Al forzar esqueleto o invalidar cache, vuelve a mostrarse hasta terminar.
        state.beginSectionLoad(DataSection.HOME_TRIPS, forceSkeleton = true)
        assertTrue(state.shouldShowSkeletonFor(DataSection.HOME_TRIPS))
        state.finishSectionLoad(DataSection.HOME_TRIPS, markLoaded = true)
        assertFalse(state.shouldShowSkeletonFor(DataSection.HOME_TRIPS))
    }

    @Test
    fun blockingOperationModal_suppressesSkeletonsAndClearsOnEnd() {
        state.applyLoginSession(
            userId = "u-1",
            fullName = "Lucia Quispe",
            email = "lucia@oneroute.pe",
            phone = "+51999111222",
            identityVerified = true,
            driverApproved = true,
            passengerRating = 5.0,
            driverRating = 5.0,
            totalTrips = 0,
            roles = listOf("pasajero", "conductor")
        )

        state.beginSectionLoad(DataSection.MY_TRIPS)
        assertTrue(state.shouldShowSkeletonFor(DataSection.MY_TRIPS))

        state.beginBlockingOperation(
            title = "Aceptando solicitud de viaje...",
            subtitle = "Reservando cupo",
            badge = "Aceptacion"
        )
        assertNotNull(state.activeBlockingOperation)
        assertFalse(state.shouldShowSkeletonFor(DataSection.MY_TRIPS))

        state.endBlockingOperation()
        assertNull(state.activeBlockingOperation)
        assertTrue(state.shouldShowSkeletonFor(DataSection.MY_TRIPS))
    }

    @Test
    fun clearAuthSession_resetsLoadingCacheAndBlockingModal() {
        state.applyLoginSession(
            userId = "u-1",
            fullName = "Lucia Quispe",
            email = "lucia@oneroute.pe",
            phone = "+51999111222",
            identityVerified = true,
            driverApproved = false,
            passengerRating = 5.0,
            driverRating = 0.0,
            totalTrips = 0,
            roles = listOf("pasajero")
        )
        state.beginSectionLoad(DataSection.WALLET)
        state.finishSectionLoad(DataSection.WALLET, markLoaded = true)
        assertTrue(state.hasSectionCache(DataSection.WALLET))
        state.invalidateSection(DataSection.WALLET)
        assertFalse(state.hasSectionCache(DataSection.WALLET))

        state.beginSectionLoad(DataSection.WALLET)
        state.finishSectionLoad(DataSection.WALLET, markLoaded = true)
        state.beginBlockingOperation("Enviando reclamo...", "Procesando", "Reclamo")

        state.clearAuthSession()

        assertFalse(state.hasSectionCache(DataSection.WALLET))
        assertTrue(state.loadingSections.isEmpty())
        assertTrue(state.loadedSections.isEmpty())
        assertNull(state.activeBlockingOperation)
    }
}

class AppNavigatorTest {
    @Test
    fun navigateAndBack_trackDirection() {
        val nav = AppNavigator(Route.Home)

        nav.navigate(Route.TripDetail("at1"))
        assertEquals(Route.TripDetail("at1"), nav.current)
        assertTrue(nav.lastWasForward)

        assertTrue(nav.back())
        assertEquals(Route.Home, nav.current)
        assertFalse(nav.lastWasForward)
        assertFalse(nav.back())
    }

    @Test
    fun selectTab_keepsHomeAsSingleBackTarget() {
        val nav = AppNavigator(Route.Home)

        nav.selectTab(MainTab.BUSCAR)
        nav.selectTab(MainTab.PERFIL)

        assertEquals(Route.Profile, nav.current)
        assertEquals(2, nav.depth)
        nav.back()
        assertEquals(Route.Home, nav.current)
    }

    @Test
    fun selectTab_onCurrentTabDoesNotChangeEntry() {
        val nav = AppNavigator(Route.Home)
        val entry = nav.entryId

        nav.selectTab(MainTab.INICIO)

        assertEquals(entry, nav.entryId)
    }

    @Test
    fun resetTo_clearsHistory() {
        val nav = AppNavigator(Route.Splash)
        nav.navigate(Route.Onboarding)
        nav.navigate(Route.Login)

        nav.resetTo(Route.Home)

        assertEquals(1, nav.depth)
        assertFalse(nav.canGoBack)
    }
}
