package com.oneroute.data.model

enum class WalletType(val label: String) {
    COMISIONES("Comisiones")
}

enum class PaymentKind(val wireCode: String, val displayLabel: String) {
    EFECTIVO("efectivo", "Efectivo"),
    YAPE("yape", "Yape"),
    PLIN("plin", "Plin"),
    BIM("bim", "Bim"),
    OTROS("otros", "Otros");

    companion object {
        fun fromWire(raw: String?): PaymentKind {
            val clean = raw?.trim()?.lowercase().orEmpty()
            return entries.firstOrNull { it.wireCode == clean || it.displayLabel.lowercase() == clean }
                ?: EFECTIVO
        }

        fun labelForWire(raw: String?): String = fromWire(raw).displayLabel
    }
}

data class PaymentMethod(
    val id: String,
    val name: String,
    val detail: String,
    val kind: PaymentKind
) {
    val wireCode: String get() = kind.wireCode
}

data class WalletTransaction(
    val id: String,
    val title: String,
    val subtitle: String,
    val amount: Double,
    val statusLabel: String,
    val walletType: WalletType = WalletType.COMISIONES
)

data class EmergencyContact(
    val id: String,
    val name: String,
    val relationship: String,
    val phone: String,
    val isPrimary: Boolean = false
)

data class TripIncidentRecord(
    val id: String,
    val tripId: String,
    val category: String,
    val description: String,
    val locationLabel: String,
    val createdAt: String,
    val status: String = "Pendiente"
)

data class UserReportRecord(
    val id: String,
    val tripId: String,
    val reportedUserName: String,
    val categories: List<String>,
    val description: String,
    val createdAt: String,
    val status: String = "Recibido (Inmutable)"
)

data class ReceivedReportCase(
    val id: String,
    val tripLabel: String,
    val category: String,
    val summary: String,
    val notifiedAt: String,
    val remainingCalendarDays: Int,
    val defenseSubmitted: Boolean = false,
    val defenseText: String? = null
)

data class FaqTopic(
    val title: String,
    val subtitle: String,
    val articleCount: Int
)

data class FaqArticle(
    val id: String,
    val category: String,
    val question: String,
    val popular: Boolean = false
)
