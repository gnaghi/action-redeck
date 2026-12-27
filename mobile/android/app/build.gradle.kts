// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import java.io.FileInputStream
import java.util.Properties

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

// Release signing. No secret lives in the repository: the keystore and its
// passwords are read from a key.properties file outside the tree, by default
// ~/.config/redeck/key.properties (override with REDECK_KEY_PROPERTIES).
// See ../key.properties.example and mobile/README.md.
// If the file is missing, release builds fall back to the debug key and a
// warning is printed instead of failing the build.
val keyPropertiesFile: File = System.getenv("REDECK_KEY_PROPERTIES")
    ?.takeIf { it.isNotBlank() }
    ?.let { File(it) }
    ?: File(System.getProperty("user.home"), ".config/redeck/key.properties")
val hasReleaseKey: Boolean = keyPropertiesFile.isFile
val keyProperties = Properties().apply {
    if (hasReleaseKey) {
        FileInputStream(keyPropertiesFile).use { load(it) }
    }
}

fun requireKeyProperty(name: String): String =
    keyProperties.getProperty(name)?.trim()?.takeIf { it.isNotEmpty() }
        ?: throw GradleException(
            "redeck: champ '$name' manquant dans $keyPropertiesFile / " +
                "missing field '$name' in $keyPropertiesFile"
        )

fun resolveStoreFile(raw: String): File {
    val home = System.getProperty("user.home")
    val expanded = if (raw == "~" || raw.startsWith("~/")) home + raw.substring(1) else raw
    val candidate = File(expanded)
    val resolved =
        if (candidate.isAbsolute) candidate
        else File(keyPropertiesFile.absoluteFile.parentFile, expanded)
    if (!resolved.isFile) {
        throw GradleException(
            "redeck: keystore introuvable : $resolved (storeFile dans $keyPropertiesFile) / " +
                "keystore not found: $resolved (storeFile in $keyPropertiesFile)"
        )
    }
    return resolved
}

val releaseRequested: Boolean = gradle.startParameter.taskNames.any {
    it.contains("release", ignoreCase = true)
}
if (!hasReleaseKey && releaseRequested) {
    logger.warn(
        """
        |
        |redeck: AVERTISSEMENT : $keyPropertiesFile introuvable ; l'APK release est signé avec la clé de DEBUG.
        |          Voir mobile/README.md (« Signature release ») pour créer la clé.
        |redeck: WARNING: $keyPropertiesFile not found; the release APK is signed with the DEBUG key.
        |          See mobile/README.md ("Release signing") to create the key.
        |
        """.trimMargin()
    )
}

android {
    namespace = "org.redeck.app"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "org.redeck.app"
        // You can update the following values to match your application needs.
        // For more information, see: https://flutter.dev/to/review-gradle-config.
        // 24: required by flutter_secure_storage 11.
        minSdk = 24
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    signingConfigs {
        if (hasReleaseKey) {
            create("release") {
                storeFile = resolveStoreFile(requireKeyProperty("storeFile"))
                storePassword = requireKeyProperty("storePassword")
                keyAlias = requireKeyProperty("keyAlias")
                keyPassword = requireKeyProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            // Debug-key fallback keeps `flutter build apk --release` working
            // on machines without the release keystore (warning printed above).
            signingConfig = if (hasReleaseKey) {
                signingConfigs.getByName("release")
            } else {
                signingConfigs.getByName("debug")
            }
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

flutter {
    source = "../.."
}
