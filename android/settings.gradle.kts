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
include(":feature:lens")
include(":feature:workspace")
include(":feature:library")
include(":feature:agents")
include(":feature:docs")
include(":feature:image")
include(":feature:usage")
include(":feature:wallet")
include(":feature:plans")
include(":feature:auth")
include(":feature:onboarding")
