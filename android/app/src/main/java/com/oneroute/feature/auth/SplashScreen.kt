package com.oneroute.feature.auth

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Android
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.oneroute.core.components.BrandLogo
import com.oneroute.core.navigation.AppNavigator
import com.oneroute.core.navigation.Route
import com.oneroute.core.theme.CanvasBackground
import com.oneroute.core.theme.CardSurface
import com.oneroute.core.theme.OutlineSoft
import com.oneroute.core.theme.PrimaryBlue
import com.oneroute.core.theme.TextMuted
import com.oneroute.core.theme.TextPrimary
import com.oneroute.core.theme.TextSecondary
import com.oneroute.data.remote.auth.LocalAuthController
import kotlinx.coroutines.delay
import kotlin.time.TimeSource

private const val MIN_SPLASH_MS = 320L

@Composable
fun SplashScreen(nav: AppNavigator) {
    val authController = LocalAuthController.current
    LaunchedEffect(authController) {
        val mark = TimeSource.Monotonic.markNow()
        val restored = authController?.restoreSessionIfPresent() ?: false
        val remainingMs = MIN_SPLASH_MS - mark.elapsedNow().inWholeMilliseconds
        if (remainingMs > 0) {
            delay(remainingMs)
        }
        if (restored) {
            nav.resetTo(Route.Home)
        } else {
            nav.resetTo(Route.Onboarding)
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(CanvasBackground)
            .statusBarsPadding()
            .navigationBarsPadding()
            .padding(horizontal = 24.dp, vertical = 20.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Spacer(Modifier.weight(1f))

        Box(
            modifier = Modifier
                .size(116.dp)
                .clip(CircleShape)
                .background(CardSurface)
                .border(1.dp, OutlineSoft, CircleShape)
                .padding(12.dp),
            contentAlignment = Alignment.Center
        ) {
            BrandLogo(size = 92)
        }

        Spacer(Modifier.height(20.dp))

        Text(
            text = buildAnnotatedString {
                withStyle(SpanStyle(color = TextPrimary, fontWeight = FontWeight.ExtraBold)) { append("One ") }
                withStyle(SpanStyle(color = PrimaryBlue, fontWeight = FontWeight.ExtraBold)) { append("Route") }
            },
            style = MaterialTheme.typography.headlineLarge
        )

        Spacer(Modifier.height(6.dp))
        Text("Preparando One Route...", style = MaterialTheme.typography.bodyMedium, color = TextSecondary)

        Spacer(Modifier.height(24.dp))

        CircularProgressIndicator(color = PrimaryBlue, strokeWidth = 3.dp, modifier = Modifier.size(28.dp))

        Spacer(Modifier.weight(1f))

        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Icon(Icons.Rounded.Android, contentDescription = null, tint = TextMuted, modifier = Modifier.size(16.dp))
            Text("v2.4.0", style = MaterialTheme.typography.bodySmall, color = TextMuted)
        }
        Spacer(Modifier.height(8.dp))
    }
}
