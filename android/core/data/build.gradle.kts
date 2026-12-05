plugins {
    alias(libs.plugins.tthoron.android.library)
    alias(libs.plugins.tthoron.android.hilt)
}

android {
    namespace = "ai.tthoron.core.data"
}

dependencies {
    api(project(":core:domain"))
}
