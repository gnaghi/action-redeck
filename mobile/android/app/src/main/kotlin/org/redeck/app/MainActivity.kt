// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package org.redeck.app

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.OpenableColumns
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.util.concurrent.Executors

/**
 * Opens and saves one document with the system picker (storage access
 * framework): no storage permission, the app only gets the picked document.
 *
 * Android may destroy this activity while the picker is in front. The state
 * needed to finish is therefore saved: a file picked then is kept for
 * `takePending`, and a file to save waits in the private cache directory.
 */
class MainActivity : FlutterActivity() {
    private val io = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())

    /** Dart call waiting for the picker; null after the activity was recreated. */
    private var pending: MethodChannel.Result? = null

    /** Picker in front: 0, REQUEST_OPEN or REQUEST_SAVE. */
    private var request = 0
    private var maxBytes = DEFAULT_MAX

    /** A file to save is being prepared. Not saved with the state: no picker yet. */
    private var preparing = false

    /** Answer that found nobody waiting (see [takePending]). */
    private var unclaimed: ((MethodChannel.Result) -> Unit)? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        // Before super: it starts Dart, which may call takePending at once.
        savedInstanceState?.let {
            request = it.getInt(KEY_REQUEST, 0)
            maxBytes = it.getInt(KEY_MAX, DEFAULT_MAX)
        }
        super.onCreate(savedInstanceState)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putInt(KEY_REQUEST, request)
        outState.putInt(KEY_MAX, maxBytes)
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL)
            .setMethodCallHandler { call, result ->
                when (call.method) {
                    "open" -> open(call, result)
                    "save" -> save(call, result)
                    "takePending" -> takePending(result)
                    else -> result.notImplemented()
                }
            }
    }

    override fun onDestroy() {
        io.shutdown()
        super.onDestroy()
    }

    private fun open(call: MethodCall, result: MethodChannel.Result) {
        if (request != 0 || preparing) return result.error("busy", null, null)
        maxBytes = call.argument<Int>("maxBytes") ?: DEFAULT_MAX
        // .CT has no registered MIME type: any file can be picked, the Deck
        // checks the content.
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT)
            .addCategory(Intent.CATEGORY_OPENABLE)
            .setType("*/*")
        launch(intent, REQUEST_OPEN, result)
    }

    private fun save(call: MethodCall, result: MethodChannel.Result) {
        if (request != 0 || preparing) return result.error("busy", null, null)
        val bytes = call.argument<ByteArray>("bytes")
        val name = call.argument<String>("name")
        if (bytes == null || name == null) return result.error("bad_arguments", null, null)
        preparing = true
        io.execute {
            val ok = try {
                saveFile().writeBytes(bytes)
                true
            } catch (e: IOException) {
                false
            }
            main.post {
                preparing = false
                if (!ok) {
                    result.error("write_failed", null, null)
                } else {
                    val intent = Intent(Intent.ACTION_CREATE_DOCUMENT)
                        .addCategory(Intent.CATEGORY_OPENABLE)
                        // Keeps the .CT extension of the title as it is.
                        .setType("application/octet-stream")
                        .putExtra(Intent.EXTRA_TITLE, name)
                    launch(intent, REQUEST_SAVE, result)
                }
            }
        }
    }

    private fun launch(intent: Intent, code: Int, result: MethodChannel.Result) {
        try {
            @Suppress("DEPRECATION")
            startActivityForResult(intent, code)
            request = code
            pending = result
        } catch (e: ActivityNotFoundException) {
            result.error("no_picker", null, null)
        }
    }

    /** The file picked for a previous instance of this activity, or null. */
    private fun takePending(result: MethodChannel.Result) {
        val answer = unclaimed
        unclaimed = null
        when {
            answer != null -> answer(result)
            // The picker is still in front, or its answer is on its way.
            request == REQUEST_OPEN && pending == null -> pending = result
            else -> result.success(null)
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != REQUEST_OPEN && requestCode != REQUEST_SAVE) {
            // Plugins (camera permission...).
            @Suppress("DEPRECATION")
            super.onActivityResult(requestCode, resultCode, data)
            return
        }
        val uri = if (resultCode == Activity.RESULT_OK) data?.data else null
        val max = maxBytes
        io.execute {
            val answer = if (requestCode == REQUEST_OPEN) readAnswer(uri, max) else writeAnswer(uri)
            main.post { deliver(requestCode, answer) }
        }
    }

    private fun deliver(code: Int, answer: (MethodChannel.Result) -> Unit) {
        val waiting = pending
        pending = null
        request = 0
        when {
            waiting != null -> answer(waiting)
            // The Dart side of a save is gone with the old activity: the file
            // is written, there is nobody to tell.
            code == REQUEST_OPEN -> unclaimed = answer
        }
    }

    private fun readAnswer(uri: Uri?, max: Int): (MethodChannel.Result) -> Unit {
        if (uri == null) return { it.success(null) }
        return try {
            val bytes = readCapped(uri, max)
            if (bytes == null) {
                { it.error("too_large", null, null) }
            } else {
                val name = displayName(uri);
                { it.success(mapOf("name" to name, "bytes" to bytes)) }
            }
        } catch (e: Exception) {
            // Providers throw anything: IOException, SecurityException,
            // IllegalStateException... Nothing about the file is logged.
            { it.error("read_failed", null, null) }
        }
    }

    /** Null when the document is larger than [max]; never holds more than that. */
    private fun readCapped(uri: Uri, max: Int): ByteArray? {
        val input = contentResolver.openInputStream(uri) ?: throw IOException("no stream")
        input.use {
            val out = ByteArrayOutputStream()
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val n = it.read(buffer)
                if (n < 0) return out.toByteArray()
                if (out.size() + n > max) return null
                out.write(buffer, 0, n)
            }
        }
    }

    private fun displayName(uri: Uri): String {
        val name = try {
            contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
                if (it.moveToFirst() && !it.isNull(0)) it.getString(0) else null
            }
        } catch (e: Exception) {
            null
        }
        return name ?: uri.lastPathSegment ?: ""
    }

    private fun writeAnswer(uri: Uri?): (MethodChannel.Result) -> Unit {
        val file = saveFile()
        try {
            if (uri == null) return { it.success(false) }
            // "wt": truncates a file that is being replaced.
            val output = contentResolver.openOutputStream(uri, "wt") ?: throw IOException("no stream")
            output.use { out -> file.inputStream().use { it.copyTo(out) } }
            return { it.success(true) }
        } catch (e: Exception) {
            return { it.error("write_failed", null, null) }
        } finally {
            file.delete()
        }
    }

    private fun saveFile() = File(cacheDir, "export.ct")

    private companion object {
        const val CHANNEL = "org.redeck.app/files"
        const val REQUEST_OPEN = 0x5244
        const val REQUEST_SAVE = 0x5245
        const val KEY_REQUEST = "redeck.files.request"
        const val KEY_MAX = "redeck.files.max"
        const val DEFAULT_MAX = 2 * 1024 * 1024
    }
}
