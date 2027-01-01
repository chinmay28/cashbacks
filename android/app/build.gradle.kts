import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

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

dependencies {
    implementation(project(":core"))
    implementation("androidx.work:work-runtime:2.12.0")
    // Geofencing: Android watches for the saved places and wakes the app.
    implementation("com.google.android.gms:play-services-location:21.4.0")

    testImplementation("junit:junit:4.13.2")
}
