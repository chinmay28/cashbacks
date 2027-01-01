import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// The Go engine, built into jniLibs by scripts/build-android.sh. It is a
// static linux/arm64 binary. Without it the app still builds, as a client
// for a server only; a release build (-Pcashbacks.requireEngine=true) refuses.
val engineAbis = listOf("arm64-v8a")
val engineBinaries = engineAbis.map {
    layout.projectDirectory.file("src/main/jniLibs/$it/libcashbacks_engine.so").asFile
}
val engineBuilt = engineBinaries.all { it.exists() }

// Release signing comes from the environment; without it a release build is
// signed with the debug key.
val keystorePath: String? = System.getenv("CASHBACKS_KEYSTORE")

android {
    namespace = "io.github.chinmay28.cashbacks"
    compileSdk = 36

    defaultConfig {
        applicationId = "io.github.chinmay28.cashbacks"
        minSdk = 26
        targetSdk = 36
        versionCode = (findProperty("cashbacks.versionCode") as String?)?.toIntOrNull()?.coerceAtLeast(1) ?: 1
        versionName = (findProperty("cashbacks.versionName") as String?) ?: "dev"
        // With the engine inside, the app installs only where the engine runs.
        if (engineBuilt) ndk { abiFilters += engineAbis }
    }

    signingConfigs {
        if (keystorePath != null) {
            create("release") {
                storeFile = file(keystorePath)
                storePassword = System.getenv("CASHBACKS_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("CASHBACKS_KEY_ALIAS")
                keyPassword = System.getenv("CASHBACKS_KEY_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName(if (keystorePath != null) "release" else "debug")
        }
    }

    packaging {
        // The engine is an executable named like a library. Android lets an
        // app run files from its native library directory, and only extracts
        // them there with legacy packaging on.
        jniLibs { useLegacyPackaging = true }
    }

    testOptions {
        unitTests.all {
            // RealEngineTest drives a host-native engine when one was built.
            it.systemProperty("cashbacks.hostEngine", layout.buildDirectory.file("host-engine/cashbacks-engine").get().asFile.path)
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    lint {
        abortOnError = true
        warningsAsErrors = false
    }
}

kotlin {
    compilerOptions { jvmTarget.set(JvmTarget.JVM_17) }
}

val checkEngine by tasks.registering {
    description = "Refuses a build that must carry the Go engine when it has not been built into jniLibs."
    val required = (findProperty("cashbacks.requireEngine") as String?) == "true"
    val missing = engineBinaries.filterNot { it.exists() }.map { it.path }
    doLast {
        if (missing.isNotEmpty()) {
            val message = "The Go engine is not built (${missing.joinToString()}). Run scripts/build-android.sh."
            if (required) throw GradleException(message) else logger.warn("warning: $message This build can only connect to a server.")
        }
    }
}
tasks.named("preBuild") { dependsOn(checkEngine) }

dependencies {
    implementation(project(":core"))
    implementation("androidx.work:work-runtime:2.12.0")
    // Geofencing: Android watches for the saved places and wakes the app.
    implementation("com.google.android.gms:play-services-location:21.4.0")

    testImplementation("junit:junit:4.13.2")
}
