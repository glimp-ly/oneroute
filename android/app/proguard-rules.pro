# Keep generic signatures, annotations, and enclosing method metadata for Retrofit and Gson.
-keepattributes Signature,InnerClasses,EnclosingMethod
-keepattributes *Annotation*

# Gson
-keep class com.google.gson.reflect.TypeToken { *; }
-keep class * extends com.google.gson.reflect.TypeToken
-keepclassmembers,allowobfuscation class * {
    @com.google.gson.annotations.SerializedName <fields>;
}

# OneRoute DTOs, network contracts, and maps models serialized with Gson
-keep class com.oneroute.data.remote.** { *; }
-keep class com.oneroute.core.network.** { *; }
-keep class com.oneroute.core.maps.** { *; }

# Retrofit
-keepclassmembers,allowshrinking,allowobfuscation interface * {
    @retrofit2.http.* <methods>;
}
-dontwarn org.codehaus.mojo.animal_sniffer.IgnoreJRERequirement
-dontwarn javax.annotation.**
-dontwarn kotlin.Unit
-dontwarn retrofit2.Platform$Java8

# OkHttp and Okio
-dontwarn okhttp3.**
-dontwarn okio.**
-dontwarn javax.net.ssl.**
-keepnames class okhttp3.internal.publicsuffix.PublicSuffixDatabase

# AndroidX Credentials and Google Identity
-keep class androidx.credentials.** { *; }
-keep class com.google.android.libraries.identity.googleid.** { *; }
-dontwarn androidx.credentials.**
-dontwarn com.google.android.libraries.identity.googleid.**

# osmdroid
-keep class org.osmdroid.** { *; }
-dontwarn org.osmdroid.**
