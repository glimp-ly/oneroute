package com.oneroute.core.notifications

import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class EmergencyAlertWindowTest {
    @Test
    fun cancelAffectsOnlyTheMatchingPendingAlert() = runTest {
        EmergencyAlertWindow.register("first")
        EmergencyAlertWindow.register("second")
        try {
            EmergencyAlertWindow.cancel("first")
            assertTrue(EmergencyAlertWindow.waitForCancellation("first"))
            assertFalse(EmergencyAlertWindow.waitForCancellation("second"))
        } finally {
            EmergencyAlertWindow.close("first")
            EmergencyAlertWindow.close("second")
        }
    }
}
