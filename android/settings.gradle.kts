pluginManagement {
    includeBuild("build-logic")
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

rootProject.name = "tthoron"

include(":app")
include(":core:model")
include(":core:domain")
include(":core:data")
include(":core:datastore")
include(":core:navigation")
include(":core:designsystem")
include(":core:ui")
include(":feature:desk")
include(":feature:thread")
include(":feature:settings")
