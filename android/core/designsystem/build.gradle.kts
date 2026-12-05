plugins {
    alias(libs.plugins.tthoron.android.library.compose)
}

android {
    namespace = "ai.tthoron.core.designsystem"
}

dependencies {
    api(libs.androidx.compose.foundation)
    api(libs.androidx.compose.material3)
    api(libs.androidx.compose.material.icons.extended)
    api(libs.androidx.compose.ui)
    implementation(libs.androidx.core.ktx)
}
