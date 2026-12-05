plugins {
    alias(libs.plugins.tthoron.android.application.compose)
    alias(libs.plugins.tthoron.android.hilt)
}

android {
    namespace = "ai.tthoron.app"

    defaultConfig {
        applicationId = "ai.tthoron.app"
        versionCode = 1
        versionName = "0.1.0"
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            // TODO(APP-001): release signing from env; flavors per build-logic SPEC §4.
        }
    }
}

dependencies {
    implementation(project(":core:model"))
    implementation(project(":core:domain"))
    implementation(project(":core:data"))
    implementation(project(":core:datastore"))
    implementation(project(":core:navigation"))
    implementation(project(":core:designsystem"))
    implementation(project(":feature:desk"))
    implementation(project(":feature:thread"))
    implementation(project(":feature:settings"))
    implementation(project(":feature:lens"))
    implementation(project(":feature:workspace"))
    implementation(project(":feature:library"))
    implementation(project(":feature:agents"))
    implementation(project(":feature:docs"))
    implementation(project(":feature:image"))
    implementation(project(":feature:usage"))
    implementation(project(":feature:wallet"))
    implementation(project(":feature:plans"))
    implementation(project(":feature:auth"))
    implementation(project(":feature:onboarding"))

    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.compose.material.icons.extended)
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.core.splashscreen)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.navigation.compose)
    implementation(libs.androidx.hilt.navigation.compose)
    implementation(libs.kotlinx.serialization.json)
}
