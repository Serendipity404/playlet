import java.util.Base64
import java.util.Properties

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

// Flutter passes each --dart-define as an individually encoded Gradle property.
val channel =
    providers
        .gradleProperty("dart-defines")
        .orNull
        .orEmpty()
        .split(',')
        .map { String(Base64.getDecoder().decode(it), Charsets.UTF_8) }
        .lastOrNull { it.startsWith("CHANNEL=") }
        ?.substringAfter('=') ?: "personal"
require(channel == "personal" || channel == "family") { "CHANNEL must be personal or family" }

val signingDir =
    file(
        System.getenv("PLAYLET_SIGNING_DIR")
            ?: "${System.getProperty("user.home")}/.config/playlet",
    )
val signingFile = signingDir.resolve("key.properties")

android {
    namespace = "app.playlet.playlet"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = if (channel == "family") "app.playlet.playlet.family" else "app.playlet.playlet"
        manifestPlaceholders["appName"] = if (channel == "family") "Playlet 家庭版" else "Playlet"
        minSdk = maxOf(24, flutter.minSdkVersion)
        targetSdk = flutter.targetSdkVersion
        // Only advertise architectures with both the Flutter engine and Go core.
        ndk {
            abiFilters.clear()
            abiFilters.addAll(listOf("arm64-v8a", "x86_64"))
        }
        // Uses the version code from pubspec.yaml. When using split APKs, 1000 * ABI_VERSION
        // is added automatically by Flutter. (https://developer.android.com/studio/build/configure-apk-splits#configure-APK-versions)
        // You can force using the value of versionCode by specifying the `-P force-version-code-ignoring-abi=true`
        // flag during build.
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    signingConfigs {
        create("playlet") {
            storeFile = signingDir.resolve("playlet.p12")
            keyAlias = "playlet"
            if (signingFile.exists()) {
                val secrets = Properties()
                signingFile.inputStream().use { secrets.load(it) }
                storePassword = secrets.getProperty("storePassword")
                keyPassword = storePassword
            }
        }
    }
    buildTypes {
        release {
            signingConfig = signingConfigs.getByName("playlet")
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
