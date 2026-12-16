package com.oneroute.feature.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ViewList
import androidx.compose.material.icons.rounded.Map
import androidx.compose.material.icons.rounded.SearchOff
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.FabPosition
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.AppBottomBar
import com.oneroute.core.components.AppCard
import com.oneroute.core.components.AppTopBar
import com.oneroute.core.components.CounterStepper
import com.oneroute.core.components.IconBubble
import com.oneroute.core.components.MainTab
import com.oneroute.core.components.ScreenList
import com.oneroute.core.components.SelectChip
import com.oneroute.core.maps.MapLatLng
import com.oneroute.core.maps.MapPin
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.AppState
import com.oneroute.core.navigation.DataSection
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.DangerContainer
import com.oneroute.core.theme.DangerRed
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.PrimaryBlueDark
import com.oneroute.core.theme.PrimaryContainer
import com.oneroute.core.theme.SoftContainer
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.model.AvailableTrip
import com.oneroute.data.remote.bookings.LocalBookingsController
import java.time.LocalDate
import java.time.ZoneId
import java.util.Locale

internal enum class TripOrder(val title: String) {
    NEARBY("Más cercanos"), PRICE("Menor precio"), DEPARTURE("Salida próxima"), RATING("Calificación 4.8+")
}

internal fun List<AvailableTrip>.searchResults(passengers: Int, order: TripOrder): List<AvailableTrip> {
    val available = filter { it.seatsLeft >= passengers }
    return when (order) {
        TripOrder.NEARBY -> available // PostGIS ya ordena por cercanía a ambos puntos.
        TripOrder.PRICE -> available.sortedBy { it.price }
        TripOrder.DEPARTURE -> available.sortedBy { it.departure }
        TripOrder.RATING -> available.filter { it.driver.rating >= 4.8 }.sortedByDescending { it.driver.rating }
    }
}

@Composable
fun SearchTripsScreen(state: AppState, nav: AppNavigator) {
    val bookingsController = LocalBookingsController.current
    val pickup = state.searchPickup
    val dropoff = state.searchDropoff
    val samePoint = pickup != null && pickup.point == dropoff?.point
    val spatial = pickup != null && dropoff != null && !samePoint
    val partial = (pickup == null) != (dropoff == null)
    val dates = listOf("Todos", "Hoy", "Mañana")
    val selectedDate = state.searchDateIndex
    val passengers = state.searchPassengers
    var order by rememberSaveable(spatial) { mutableStateOf(if (spatial) TripOrder.NEARBY else TripOrder.PRICE) }
    var showMapView by rememberSaveable { mutableStateOf(false) }
    var selectedMapTripId by remember(pickup, dropoff, selectedDate, passengers, order) { mutableStateOf<String?>(null) }
    var road by remember(pickup, dropoff) { mutableStateOf(emptyList<MapLatLng>()) }
    val listState = rememberLazyListState()
    LaunchedEffect(showMapView) { listState.scrollToItem(0) }

    val selectedDateIso = when (selectedDate) {
        1 -> LocalDate.now(ZoneId.of("America/Lima")).toString()
        2 -> LocalDate.now(ZoneId.of("America/Lima")).plusDays(1).toString()
        else -> null
    }
    fun search(retry: Boolean = false) {
        if (state.isAuthenticated && !samePoint && !partial) {
            bookingsController?.searchTrips(
                seats = passengers, useSpatialFilter = spatial, dateIso = selectedDateIso,
                section = DataSection.SEARCH_TRIPS, forceSkeleton = retry
            )
        }
    }
    LaunchedEffect(bookingsController, state.isAuthenticated, pickup, dropoff, passengers, selectedDateIso) {
        search()
    }

    val filteredTrips = remember(state.availableTrips, passengers, order, partial, samePoint, state.bookingsBusy, state.bookingsError, state.isAuthenticated) {
        if (partial || samePoint || spatial && !state.isAuthenticated || state.bookingsBusy || state.bookingsError != null) emptyList()
        else state.availableTrips.searchResults(passengers, order)
    }
    val pins = remember(filteredTrips, selectedMapTripId, pickup, showMapView) {
        if (!showMapView) emptyList() else filteredTrips.mapNotNull { trip ->
            val point = closestRoadPoint(trip.road, pickup?.point) ?: return@mapNotNull null
            MapPin(trip.id, "${trip.driver.name} · S/ ${trip.price}", point, selectedMapTripId == trip.id)
        }
    }
    val highlighted = filteredTrips.firstOrNull { it.id == selectedMapTripId && showMapView }
    val otherTrips = filteredTrips.filterNot { it.id == highlighted?.id }

    Scaffold(
        topBar = {
            AppTopBar(
                title = "Buscar", showBrandLogo = true,
                onNotifications = { nav.navigate(Route.Notifications) },
                unreadNotifications = state.unreadNotifications,
                avatarInitials = state.currentUser.initials,
                onAvatarClick = { nav.selectTab(MainTab.PERFIL) }
            )
        },
        bottomBar = {
            AppBottomBar(
                MainTab.BUSCAR, onSelect = nav::selectTab,
                tripBadge = state.scheduledTripsForActiveRole.size,
                driverMode = state.driverModeEnabled
            )
        },
        floatingActionButton = {
            ExtendedFloatingActionButton(
                onClick = { showMapView = !showMapView }, containerColor = PrimaryBlue,
                contentColor = Color.White, shape = CircleShape,
                icon = { Icon(if (showMapView) Icons.AutoMirrored.Rounded.ViewList else Icons.Rounded.Map, null) },
                text = { Text(if (showMapView) "Ver lista" else "Ver en mapa", style = MaterialTheme.typography.labelLarge) }
            )
        },
        floatingActionButtonPosition = FabPosition.Center,
        containerColor = CanvasBackground
    ) { padding ->
        ScreenList(padding, listState = listState) {
            item {
                NearbyRoutePicker(
                    pickup = pickup, dropoff = dropoff, road = road, showMap = showMapView, markers = pins,
                    onMarkerClick = { selectedMapTripId = it },
                    onChange = { from, to ->
                        if (from == null || to == null || from.point == to.point) road = emptyList()
                        state.selectSearchPoints(from, to)
                    },
                    onRoad = { road = it }, authenticated = state.isAuthenticated
                )
            }
            if (state.bookingsBusy) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
            if (samePoint && (!showMapView || !state.isAuthenticated)) {
                item { Text("Selecciona dos puntos diferentes.", style = MaterialTheme.typography.bodySmall, color = DangerRed) }
            }
            if (showMapView && filteredTrips.isNotEmpty()) {
                item {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(filteredTrips, key = { it.id }) { trip ->
                            SelectChip(
                                text = "${trip.driver.name.substringBefore(' ')} · ${trip.departure} · S/ ${trip.price}",
                                selected = highlighted?.id == trip.id,
                                onClick = { selectedMapTripId = trip.id }
                            )
                        }
                    }
                }
            }
            if (highlighted != null) {
                item(key = "selected-${highlighted.id}") {
                    TripOption(highlighted, spatial, true) { nav.navigate(Route.TripDetail(highlighted.id)) }
                }
            }
            item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        itemsIndexed(dates) { index, date ->
                            SelectChip(date, selectedDate == index, { state.updateSearchDateIndex(index) })
                        }
                    }
                    CounterStepper(
                        value = passengers,
                        onChange = { state.updateSearchFilters(state.searchOriginQuery, state.searchDestinationQuery, it) },
                        range = 1..4, unit = if (passengers == 1) "pasajero" else "pasajeros"
                    )
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(TripOrder.entries.filter { spatial || it != TripOrder.NEARBY }) { option ->
                            SelectChip(option.title, order == option, { order = option })
                        }
                    }
                }
            }
            if (partial || state.bookingsBusy || samePoint) {
                item { Spacer(Modifier.height(64.dp)) }
                return@ScreenList
            }
            if (spatial && !state.isAuthenticated) {
                item {
                    TextButton(onClick = { nav.navigate(Route.Login) }) { Text("Inicia sesión para buscar viajes cercanos") }
                }
            } else if (!state.bookingsError.isNullOrBlank()) {
                item {
                    AppCard(container = DangerContainer, corner = 16) {
                        Column(Modifier.padding(12.dp)) {
                            Text(state.bookingsError.orEmpty(), style = MaterialTheme.typography.bodySmall, color = DangerRed)
                            TextButton(onClick = { search(retry = true) }) { Text("Reintentar") }
                        }
                    }
                }
            } else if (filteredTrips.isEmpty()) {
                item {
                    AppCard(container = SoftContainer) {
                        Column(Modifier.fillMaxWidth().padding(20.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            IconBubble(Icons.Rounded.SearchOff, size = 48, container = PrimaryContainer, tint = PrimaryBlueDark)
                            Text(if (spatial) "Sin viajes cercanos" else "Sin viajes disponibles", style = MaterialTheme.typography.titleMedium, color = TextPrimary)
                            Text("Prueba con otros puntos, fecha o número de pasajeros.", style = MaterialTheme.typography.bodySmall, color = TextSecondary)
                            TextButton(onClick = { nav.navigate(Route.RouteRequests) }) { Text("Solicitar esta ruta") }
                        }
                    }
                }
            } else if (otherTrips.isNotEmpty()) {
                val count = filteredTrips.size
                val countLabel = when {
                    spatial && count == 1 -> "1 viaje cercano"
                    spatial -> "$count viajes cercanos"
                    count == 1 -> "1 viaje disponible"
                    else -> "$count viajes disponibles"
                }
                item {
                    Text(
                        countLabel,
                        style = MaterialTheme.typography.titleMedium, color = TextPrimary
                    )
                }
                items(otherTrips, key = { it.id }) { trip ->
                    TripOption(trip, spatial, showMapView) { nav.navigate(Route.TripDetail(trip.id)) }
                }
            }
            item { Spacer(Modifier.height(64.dp)) }
        }
    }
}

@Composable
private fun TripOption(trip: AvailableTrip, spatial: Boolean, compact: Boolean, open: () -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val pickup = trip.pickupDetourKm
        val dropoff = trip.dropoffDetourKm
        if (spatial && pickup != null && dropoff != null) {
            Text(
                String.format(Locale.US, "Distancia a la ruta · Recogida %.0f m · Descenso %.0f m", pickup * 1000, dropoff * 1000),
                style = MaterialTheme.typography.labelMedium, color = PrimaryBlueDark
            )
        }
        AvailableTripCard(trip, onClick = open, compact = compact)
    }
}
