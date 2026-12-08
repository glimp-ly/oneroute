package com.oneroute.core.maps

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

class BoundedLruCacheTest {

    @Test
    fun evictsLeastRecentlyUsedEntryWhenCapacityExceeded() {
        val cache = BoundedLruCache<String, Int>(maxEntries = 3)
        cache["a"] = 1
        cache["b"] = 2
        cache["c"] = 3

        // Touch "a" so "b" becomes the least recently used entry.
        assertEquals(1, cache["a"])

        cache["d"] = 4

        assertEquals(3, cache.size())
        assertEquals(1, cache["a"])
        assertNull(cache["b"])
        assertEquals(3, cache["c"])
        assertEquals(4, cache["d"])
    }

    @Test
    fun overwritingExistingKeyKeepsSizeBounded() {
        val cache = BoundedLruCache<String, String>(maxEntries = 2)
        cache["k1"] = "v1"
        cache["k2"] = "v2"
        cache["k1"] = "v1-updated"

        assertEquals(2, cache.size())
        assertEquals("v1-updated", cache["k1"])
        assertEquals("v2", cache["k2"])

        cache.clear()
        assertEquals(0, cache.size())
        assertNull(cache["k1"])
    }

    @Test(expected = IllegalArgumentException::class)
    fun rejectsNonPositiveMaxEntries() {
        BoundedLruCache<String, String>(0)
    }

    @Test
    fun concurrentReadsAndWritesRemainBounded() {
        val cache = BoundedLruCache<Int, Int>(maxEntries = 16)
        val threads = 4
        val pool = Executors.newFixedThreadPool(threads)
        val latch = CountDownLatch(threads)

        repeat(threads) { worker ->
            pool.execute {
                try {
                    for (i in 0 until 200) {
                        val key = (worker * 50 + i) % 40
                        cache[key] = i
                        cache[key]
                    }
                } finally {
                    latch.countDown()
                }
            }
        }

        assertTrue(latch.await(5, TimeUnit.SECONDS))
        pool.shutdownNow()
        assertTrue(cache.size() <= 16)
    }
}
