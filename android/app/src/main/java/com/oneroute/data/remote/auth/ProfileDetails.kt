package com.oneroute.data.remote.auth

data class ProfileDetails(
    val name: String = "",
    val surname: String = "",
    val department: String? = null
) {
    val needsUpdate: Boolean
        get() = name.isBlank() || department !in peruvianDepartments
}

internal fun displaySurname(value: String): String =
    value.takeUnless { it.equals("OneRoute", ignoreCase = true) }.orEmpty()

internal val peruvianDepartments = mapOf(
    "01" to "Amazonas",
    "02" to "Áncash",
    "03" to "Apurímac",
    "04" to "Arequipa",
    "05" to "Ayacucho",
    "06" to "Cajamarca",
    "07" to "Callao",
    "08" to "Cusco",
    "09" to "Huancavelica",
    "10" to "Huánuco",
    "11" to "Ica",
    "12" to "Junín",
    "13" to "La Libertad",
    "14" to "Lambayeque",
    "15" to "Lima",
    "16" to "Loreto",
    "17" to "Madre de Dios",
    "18" to "Moquegua",
    "19" to "Pasco",
    "20" to "Piura",
    "21" to "Puno",
    "22" to "San Martín",
    "23" to "Tacna",
    "24" to "Tumbes",
    "25" to "Ucayali"
)
