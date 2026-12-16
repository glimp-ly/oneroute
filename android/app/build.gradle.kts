import com.google.gms.googleservices.GoogleServicesPlugin.MissingGoogleServicesStrategy
import java.io.File
import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    id("com.google.gms.google-services")
}

googleServices {
    missingGoogleServicesStrategy = MissingGoogleServicesStrategy.WARN
}

val localProps = Properties().apply {
    val file = rootProject.file("local.properties")
    if (file.exists()) {
        file.inputStream().use { load(it) }
    }
}

fun resolveBuildString(key: String, defaultValue: String): String {
    val raw = (project.findProperty(key) as String?)
        ?: localProps.getProperty(key)
        ?: defaultValue
    return raw.trim()
}

val apiBaseUrl = resolveBuildString("API_BASE_URL", "http://10.0.2.2:8080/api/v1/")
    .let { if (it.endsWith("/")) it else "$it/" }
val wsUrl = resolveBuildString("WS_URL", "ws://10.0.2.2:8080/api/v1/ws")
val mapTilesUrl = resolveBuildString("MAP_TILES_URL", "").trimEnd('/')
require(mapTilesUrl.isEmpty() || mapTilesUrl.matches(Regex("https://[A-Za-z0-9.-]+(/[A-Za-z0-9_./-]*)?"))) {
    "MAP_TILES_URL debe ser un directorio HTTPS público sin credenciales"
}
val googleWebClientId = resolveBuildString("GOOGLE_WEB_CLIENT_ID", "")

val releaseSigningPropsFile = File(System.getProperty("user.home"), ".android/oneroute-release.properties")
val releaseSigningProps = Properties().apply {
    if (releaseSigningPropsFile.exists()) {
        releaseSigningPropsFile.inputStream().use { load(it) }
    }
}
val releaseStoreFilePath = releaseSigningProps.getProperty("storeFile")?.trim().orEmpty()
val releaseStorePassword = releaseSigningProps.getProperty("storePassword")?.trim().orEmpty()
val releaseKeyAlias = releaseSigningProps.getProperty("keyAlias")?.trim().orEmpty()
val releaseKeyPassword = releaseSigningProps.getProperty("keyPassword")?.trim().orEmpty()
val hasReleaseSigning = releaseStoreFilePath.isNotEmpty() &&
    File(releaseStoreFilePath).exists() &&
    releaseStorePassword.isNotEmpty() &&
    releaseKeyAlias.isNotEmpty() &&
    releaseKeyPassword.isNotEmpty()

android {
    namespace = "com.oneroute"
    compileSdk {
        version = release(37)
    }

    defaultConfig {
        applicationId = "com.oneroute"
        minSdk = 29
        targetSdk = 37
        versionCode = 1
        versionName = "1.0"

        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        buildConfigField("String", "API_BASE_URL", "\"$apiBaseUrl\"")
        buildConfigField("String", "MAP_TILES_URL", "\"$mapTilesUrl\"")
        buildConfigField("String", "WS_URL", "\"$wsUrl\"")
        buildConfigField("String", "GOOGLE_WEB_CLIENT_ID", "\"$googleWebClientId\"")
    }

    signingConfigs {
        if (hasReleaseSigning) {
            create("release") {
                storeFile = File(releaseStoreFilePath)
                storePassword = releaseStorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }

    buildTypes {
        release {
            if (hasReleaseSigning) {
                signingConfig = signingConfigs.getByName("release")
            }
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_11
        targetCompatibility = JavaVersion.VERSION_11
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
}

dependencies {
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.compose.material3)
    implementation(libs.materialIconsExtended)
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.graphics)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.okhttp)
    debugImplementation(libs.okhttp.logging)
    implementation(libs.retrofit)
    implementation(libs.retrofit.converter.gson)
    implementation(libs.gson)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.osmdroid.android)
    implementation(libs.androidx.credentials)
    implementation(libs.androidx.credentials.play.services.auth)
    implementation(libs.googleid)
    implementation(libs.coil.compose)
    implementation(libs.play.services.location)
    implementation(platform("com.google.firebase:firebase-bom:35.2.0"))
    implementation("com.google.firebase:firebase-messaging")
    testImplementation(libs.junit)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.kotlinx.coroutines.test)
    androidTestImplementation(platform(libs.androidx.compose.bom))
    androidTestImplementation(libs.androidx.compose.ui.test.junit4)
    androidTestImplementation(libs.androidx.espresso.core)
    androidTestImplementation(libs.androidx.junit)
    debugImplementation(libs.androidx.compose.ui.test.manifest)
    debugImplementation(libs.androidx.compose.ui.tooling)
}
