package ai.tthoron.core.data

import ai.tthoron.core.domain.AppStatusRepository
import ai.tthoron.core.model.AppStatus
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/** Always Ok until remote config exists; [debugOverride] lets debug builds preview the blockers. */
@Singleton
class FakeAppStatusRepository @Inject constructor() : AppStatusRepository {
    private val state = MutableStateFlow(AppStatus.Ok)
    override val status: StateFlow<AppStatus> = state

    override suspend fun refresh() {
        delay(1_200)
        // A retry after maintenance "succeeds" so the flow can be exercised end to end.
        if (state.value == AppStatus.Maintenance) state.value = AppStatus.Ok
    }

    override fun debugOverride(status: AppStatus) {
        state.value = status
    }
}
