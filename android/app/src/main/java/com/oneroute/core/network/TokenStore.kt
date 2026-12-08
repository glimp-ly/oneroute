package com.oneroute.core.network

import android.content.Context

data class TokenPair(
    val accessToken: String,
    val refreshToken: String
)

interface TokenStore {
    fun getTokens(): TokenPair?
    fun saveTokens(tokens: TokenPair, persist: Boolean = true)
    fun clear()
    fun hasSession(): Boolean = getTokens() != null
}

/**
 * Thread-safe in-memory token store for unit tests and Compose previews.
 */
class InMemoryTokenStore(initial: TokenPair? = null) : TokenStore {
    @Volatile
    private var current: TokenPair? = initial

    override fun getTokens(): TokenPair? = current

    override fun saveTokens(tokens: TokenPair, persist: Boolean) {
        current = tokens
    }

    override fun clear() {
        current = null
    }
}

/**
 * Persists JWT access/refresh tokens in SharedPreferences when remember-me is enabled,
 * keeping volatile in-memory tokens otherwise.
 */
class SharedPreferencesTokenStore(context: Context) : TokenStore {
    private val appContext = context.applicationContext

    private val prefs by lazy(LazyThreadSafetyMode.SYNCHRONIZED) {
        appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    }

    @Volatile
    private var cached: TokenPair? = null

    @Volatile
    private var loaded: Boolean = false

    override fun getTokens(): TokenPair? {
        if (!loaded) {
            ensureLoaded()
        }
        return cached
    }

    @Synchronized
    override fun saveTokens(tokens: TokenPair, persist: Boolean) {
        ensureLoaded()
        cached = tokens
        if (persist) {
            prefs.edit()
                .putString(KEY_ACCESS_TOKEN, tokens.accessToken)
                .putString(KEY_REFRESH_TOKEN, tokens.refreshToken)
                .apply()
        } else {
            prefs.edit().clear().apply()
        }
    }

    @Synchronized
    override fun clear() {
        ensureLoaded()
        cached = null
        prefs.edit().clear().apply()
    }

    @Synchronized
    private fun ensureLoaded() {
        if (!loaded) {
            cached = loadFromPrefs()
            loaded = true
        }
    }

    private fun loadFromPrefs(): TokenPair? {
        val access = prefs.getString(KEY_ACCESS_TOKEN, null)?.takeIf { it.isNotBlank() } ?: return null
        val refresh = prefs.getString(KEY_REFRESH_TOKEN, null)?.takeIf { it.isNotBlank() } ?: return null
        return TokenPair(accessToken = access, refreshToken = refresh)
    }

    companion object {
        private const val PREFS_NAME = "oneroute_auth_session"
        private const val KEY_ACCESS_TOKEN = "access_token"
        private const val KEY_REFRESH_TOKEN = "refresh_token"
    }
}
