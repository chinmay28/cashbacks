import org.jetbrains.kotlin.gradle.dsl.JvmTarget

// :core is plain Kotlin: the server's summary, its JSON parser, the server
// address rules and every line of text the widget shows, with no Android in
// it, so its tests run on any JVM (no SDK needed:
// ./gradlew --no-daemon -PcoreOnly :core:test).
plugins {
    id("org.jetbrains.kotlin.jvm")
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

kotlin {
    compilerOptions { jvmTarget.set(JvmTarget.JVM_17) }
}

dependencies {
    testImplementation("junit:junit:4.13.2")
}
