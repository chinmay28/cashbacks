pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "Cashbacks"
// :core is plain Kotlin (the summary model, its parser and every word the
// widget shows, JVM-tested); :app is the Android widget around it and needs
// the Android SDK. -PcoreOnly leaves :app out, for a machine without one.
include(":core")
if (!providers.gradleProperty("coreOnly").isPresent) {
    include(":app")
}
