plugins {
    alias(libs.plugins.tthoron.android.library.compose)
}

android {
    namespace = "ai.tthoron.core.ui"
}

dependencies {
    api(project(":core:designsystem"))
}
