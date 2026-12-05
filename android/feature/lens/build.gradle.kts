plugins {
    alias(libs.plugins.tthoron.android.feature)
}

android {
    namespace = "ai.tthoron.feature.lens"
}

dependencies {
    implementation(libs.androidx.camera.camera2)
    implementation(libs.androidx.camera.lifecycle)
    implementation(libs.androidx.camera.view)
}
