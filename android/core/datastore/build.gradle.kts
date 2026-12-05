plugins {
    alias(libs.plugins.tthoron.android.library)
    alias(libs.plugins.tthoron.android.hilt)
}

android {
    namespace = "ai.tthoron.core.datastore"
}

dependencies {
    api(project(":core:domain"))
    implementation(libs.androidx.datastore.preferences)
}
