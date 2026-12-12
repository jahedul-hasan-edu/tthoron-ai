import groovy.json.JsonSlurper

plugins {
    alias(libs.plugins.tthoron.android.application.compose)
    alias(libs.plugins.tthoron.android.hilt)
}

// Settings come from ONE variable, APP_CONFIG (a JSON object), in android/.env — this app's own env
// file, separate from backend/.env and web/.env. An APP_CONFIG environment variable (CI) wins over
// the file. Each build type has its own section; its values become BuildConfig fields. Never put
// secrets here: they ship inside the APK.
val appConfigKeys = setOf("app_env", "api_base_url", "web_url")
val appConfig: Map<String, Map<String, String>> = run {
    val raw = providers.environmentVariable("APP_CONFIG").orNull?.takeIf { it.isNotBlank() }
        ?: providers.fileContents(rootProject.layout.projectDirectory.file(".env")).asText.orNull
            ?.let { Regex("(?ms)^APP_CONFIG='(.*?)'\\s*$").find(it)?.groupValues?.get(1) }
        ?: return@run emptyMap()
    val parsed = runCatching { JsonSlurper().parseText(raw) }.getOrElse {
        throw GradleException("APP_CONFIG in android/.env is not valid JSON: ${it.message}")
    } as? Map<*, *> ?: throw GradleException("APP_CONFIG in android/.env must be a JSON object")
    parsed.map { (type, section) ->
        val fields = section as? Map<*, *> ?: throw GradleException("APP_CONFIG.$type must be an object")
        val unknown = fields.keys.map { it.toString() }.filterNot { it in appConfigKeys }
        if (unknown.isNotEmpty()) throw GradleException("APP_CONFIG.$type has unknown settings: ${unknown.joinToString()}")
        type.toString() to fields.entries.associate { (k, v) -> k.toString() to (v?.toString() ?: "") }
    }.toMap()
}
val appConfigDefaults = mapOf(
    "debug" to mapOf("app_env" to "local", "api_base_url" to "http://10.0.2.2:1000", "web_url" to "http://10.0.2.2:1001"),
    "release" to mapOf("app_env" to "prod", "api_base_url" to "https://api.tthoron.ai", "web_url" to "https://tthoron.ai"),
)
val unknownTypes = appConfig.keys - appConfigDefaults.keys
if (unknownTypes.isNotEmpty()) throw GradleException("APP_CONFIG has unknown build types: ${unknownTypes.joinToString()} (use debug, release)")

fun com.android.build.api.dsl.ApplicationBuildType.appConfigFields(type: String) {
    val values = appConfigDefaults.getValue(type) + appConfig[type].orEmpty().filterValues { it.isNotBlank() }
    buildConfigField("String", "APP_ENV", "\"${values.getValue("app_env")}\"")
    buildConfigField("String", "API_BASE_URL", "\"${values.getValue("api_base_url").trimEnd('/')}\"")
    buildConfigField("String", "WEB_URL", "\"${values.getValue("web_url").trimEnd('/')}\"")
}

android {
    namespace = "ai.tthoron.app"

    buildFeatures {
        buildConfig = true
    }

    defaultConfig {
        applicationId = "ai.tthoron.app"
        versionCode = 1
        versionName = "0.1.0"
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            appConfigFields("debug")
        }
        release {
            appConfigFields("release")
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
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.core.splashscreen)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.navigation.compose)
    implementation(libs.androidx.hilt.navigation.compose)
    implementation(libs.kotlinx.serialization.json)
}
