<template>
  <dialog :class="['modal', { 'modal-open': visible }]">
    <div class="modal-box atv-backup-restore-dialog">
      <h3 class="font-bold text-lg">
        {{ $t("home.dialog.backup_restore.title", { name: appName }) }}
      </h3>

      <div role="tablist" class="tabs tabs-boxed my-3">
        <button
          type="button"
          role="tab"
          class="tab"
          :class="{ 'tab-active': tab === 'backup' }"
          :aria-selected="tab === 'backup'"
          @click="tab = 'backup'"
        >
          {{ $t("home.table.button.backup") }}
        </button>
        <button
          type="button"
          role="tab"
          class="tab"
          :class="{ 'tab-active': tab === 'restore' }"
          :aria-selected="tab === 'restore'"
          @click="tab = 'restore'"
        >
          {{ $t("home.table.button.restore") }}
        </button>
        <button
          type="button"
          role="tab"
          class="tab"
          :class="{ 'tab-active': tab === 'manage' }"
          :aria-selected="tab === 'manage'"
          @click="tab = 'manage'"
        >
          {{ $t("home.dialog.backup_restore.manage") }}
        </button>
        <button
          type="button"
          role="tab"
          class="tab"
          :class="{ 'tab-active': tab === 'auto' }"
          :aria-selected="tab === 'auto'"
          @click="tab = 'auto'"
        >
          {{ $t("home.dialog.auto_backup.tab") }}
        </button>
      </div>

      <template v-if="isBusy">
        <p class="font-bold">{{ runningTitle }}</p>
        <p v-if="progress.step === 'queued'" class="py-2 text-sm opacity-80">
          {{ $t("home.dialog.operation.queued") }}
        </p>
      </template>

      <div v-if="tab === 'backup'">
        <p class="py-2 text-sm opacity-80">{{ $t("home.dialog.backup_confirm.warning") }}</p>
        <ul v-if="phase !== 'idle' && operation === 'backup'" class="atv-operation-steps">
          <li
            v-for="(step, i) in backupSteps"
            :key="step"
            :class="['atv-operation-step', 'atv-operation-step-' + stepState(step, i, backupSteps, 'backup')]"
          >
            <span class="atv-operation-step-icon">
              <span v-if="stepState(step, i, backupSteps, 'backup') === 'done'" class="atv-operation-step-done">✓</span>
              <span v-else-if="stepState(step, i, backupSteps, 'backup') === 'error'" class="atv-operation-step-error">✗</span>
              <span
                v-else-if="stepState(step, i, backupSteps, 'backup') === 'active'"
                class="loading loading-spinner loading-sm"
              ></span>
              <span v-else class="atv-operation-step-pending">•</span>
            </span>
            <div class="atv-operation-step-body">
              <div class="atv-operation-step-label">{{ stepLabel(step) }}</div>
              <template v-if="stepState(step, i, backupSteps, 'backup') === 'active'">
                <div class="atv-operation-progress">
                  <progress
                    class="progress progress-primary"
                    max="100"
                    :value="progress.percent >= 0 ? progress.percent : undefined"
                  ></progress>
                  <span v-if="progress.percent >= 0" class="text-xs">{{ progress.percent }}%</span>
                </div>
                <div v-if="progress.detail" class="atv-operation-detail text-xs opacity-70">
                  {{ progress.detail }}
                </div>
              </template>
            </div>
          </li>
        </ul>
      </div>

      <div v-else-if="tab === 'restore'">
        <p class="py-2 text-sm opacity-80">{{ $t("home.dialog.restore_pick.warning") }}</p>
        <p v-if="!backups.length" class="py-3 text-sm opacity-70">
          {{ $t("home.dialog.restore_pick.empty") }}
        </p>
        <ul v-else class="atv-restore-list">
          <li v-for="b in backups" :key="b.id">
            <label class="flex cursor-pointer items-center gap-2">
              <input
                v-model="selectedID"
                class="radio radio-primary radio-sm"
                type="radio"
                name="atv-restore-backup"
                :value="b.id"
              />
              <span class="whitespace-nowrap">{{ formatDate(b.created_at) }}</span>
              <span v-if="b.automatic" class="whitespace-nowrap text-xs opacity-60">
                · {{ $t("home.dialog.auto_backup.badge") }}
              </span>
              <span v-if="b.app_version" class="whitespace-nowrap text-xs opacity-60">· v{{ b.app_version }}</span>
              <span class="whitespace-nowrap text-xs opacity-60">· {{ formatSize(b.size) }}</span>
            </label>
          </li>
        </ul>
        <div v-if="selectedVersionMismatch" class="alert alert-warning atv-restore-warning">
          <span class="whitespace-normal break-words">{{
            $t("home.dialog.restore_pick.version_mismatch", selectedVersionMismatch)
          }}</span>
        </div>
        <ul v-if="phase !== 'idle' && operation === 'restore'" class="atv-operation-steps">
          <li
            v-for="(step, i) in restoreSteps"
            :key="step"
            :class="['atv-operation-step', 'atv-operation-step-' + stepState(step, i, restoreSteps, 'restore')]"
          >
            <span class="atv-operation-step-icon">
              <span v-if="stepState(step, i, restoreSteps, 'restore') === 'done'" class="atv-operation-step-done">✓</span>
              <span v-else-if="stepState(step, i, restoreSteps, 'restore') === 'error'" class="atv-operation-step-error">✗</span>
              <span
                v-else-if="stepState(step, i, restoreSteps, 'restore') === 'active'"
                class="loading loading-spinner loading-sm"
              ></span>
              <span v-else class="atv-operation-step-pending">•</span>
            </span>
            <div class="atv-operation-step-body">
              <div class="atv-operation-step-label">{{ stepLabel(step) }}</div>
              <template v-if="stepState(step, i, restoreSteps, 'restore') === 'active'">
                <div class="atv-operation-progress">
                  <progress
                    class="progress progress-primary"
                    max="100"
                    :value="progress.percent >= 0 ? progress.percent : undefined"
                  ></progress>
                  <span v-if="progress.percent >= 0" class="text-xs">{{ progress.percent }}%</span>
                </div>
                <div v-if="progress.detail" class="atv-operation-detail text-xs opacity-70">
                  {{ progress.detail }}
                </div>
              </template>
            </div>
          </li>
        </ul>
      </div>

      <div v-else-if="tab === 'auto'">
        <p class="py-2 text-sm opacity-80">{{ $t("home.dialog.auto_backup.tips") }}</p>
        <label class="form-control">
          <span class="label-text py-1">{{ $t("home.dialog.auto_backup.mode") }}</span>
          <select v-model="autoBackup.mode" class="select select-bordered select-sm">
            <option value="">{{ $t("home.dialog.auto_backup.mode_off") }}</option>
            <option value="interval">{{ $t("home.dialog.auto_backup.mode_interval") }}</option>
            <option value="before_refresh">
              {{ $t("home.dialog.auto_backup.mode_before_refresh") }}
            </option>
          </select>
        </label>
        <label v-if="autoBackup.mode === 'interval'" class="form-control">
          <span class="label-text py-1">{{ $t("home.dialog.auto_backup.interval_days") }}</span>
          <input
            v-model.number="autoBackup.interval_days"
            class="input input-bordered input-sm"
            type="number"
            min="1"
            max="365"
          />
        </label>
        <label v-if="autoBackup.mode" class="form-control">
          <span class="label-text py-1">{{ $t("home.dialog.auto_backup.keep") }}</span>
          <input
            v-model.number="autoBackup.keep"
            class="input input-bordered input-sm"
            type="number"
            min="1"
            max="100"
          />
        </label>
        <div v-if="autoBackupSaved" class="alert alert-success atv-operation-result">
          <span>{{ $t("home.dialog.auto_backup.saved") }}</span>
        </div>
      </div>

      <div v-else>
        <p class="py-2 text-sm opacity-80">
          {{ $t("home.dialog.backup_restore.manage_warning") }}
        </p>
        <p v-if="!backups.length" class="py-3 text-sm opacity-70">
          {{ $t("home.dialog.restore_pick.empty") }}
        </p>
        <ul v-else class="atv-restore-list">
          <li v-for="b in backups" :key="b.id" class="flex flex-wrap items-center gap-2">
            <span class="whitespace-nowrap">{{ formatDate(b.created_at) }}</span>
            <span v-if="b.automatic" class="whitespace-nowrap text-xs opacity-60">
              · {{ $t("home.dialog.auto_backup.badge") }}
            </span>
            <span v-if="b.app_version" class="whitespace-nowrap text-xs opacity-60">· v{{ b.app_version }}</span>
            <span class="whitespace-nowrap text-xs opacity-60">· {{ formatSize(b.size) }}</span>
            <span class="flex-1"></span>
            <a class="btn btn-ghost btn-xs" :href="downloadUrl(b)" :download="b.file_name">
              {{ $t("home.dialog.backup_restore.download") }}
            </a>
            <button class="btn btn-ghost btn-xs" :disabled="isBusy" @click="deleteBackup(b)">
              {{
                confirmDeleteID === b.id
                  ? $t("home.table.button.confirm_delete")
                  : $t("home.table.button.delete")
              }}
            </button>
          </li>
        </ul>
      </div>

      <template v-if="phase !== 'idle' && operation === tab">
        <div v-if="phase === 'done'" class="alert alert-success atv-operation-result">
          <span>{{ $t("home.dialog.operation.success") }}</span>
        </div>
        <div v-if="phase === 'error'" class="alert alert-error atv-operation-result">
          <span class="atv-operation-error whitespace-normal break-words">{{
            progress.error || $t("home.dialog.operation.failed")
          }}</span>
        </div>
        <div v-if="phase === 'canceled'" class="alert alert-warning atv-operation-result">
          <span>{{ $t("home.dialog.operation.canceled") }}</span>
        </div>
      </template>

      <div class="modal-action">
        <template v-if="tab === 'backup'">
          <button class="btn" :disabled="isBusy" @click="close">
            {{ $t("home.dialog.operation.close") }}
          </button>
          <button class="btn btn-primary" :disabled="isBusy" @click="startBackup">
            {{ $t("home.dialog.operation.execute") }}
          </button>
        </template>
        <template v-else-if="tab === 'restore'">
          <button class="btn" :disabled="isBusy" @click="close">
            {{ $t("home.dialog.operation.close") }}
          </button>
          <button class="btn btn-primary" :disabled="isBusy || !selectedID" @click="startRestore">
            {{ $t("home.dialog.operation.execute") }}
          </button>
        </template>
        <template v-else-if="tab === 'auto'">
          <button class="btn" @click="close">
            {{ $t("home.dialog.operation.close") }}
          </button>
          <button class="btn btn-primary" @click="saveAutoBackup">
            {{ $t("home.dialog.auto_backup.save") }}
          </button>
        </template>
        <button v-else class="btn" :disabled="isBusy" @click="close">
          {{ $t("home.dialog.operation.close") }}
        </button>
        <button
          v-if="isBusy && progress.cancelable"
          class="btn btn-warning"
          :disabled="cancelRequested"
          @click="cancelOperation"
        >
          {{
            cancelRequested
              ? $t("home.dialog.operation.canceling")
              : $t("home.dialog.operation.cancel")
          }}
        </button>
      </div>
    </div>
  </dialog>
</template>

<script>
import dayjs from "dayjs";
import api from "@/api/api";

// AppBackupRestoreDialog manages one app's data backups: its tabs start a
// backup, pick one to restore, manage (delete) saved backups, or set up the
// automatic backup of the app. A started
// backup or restore shows its live progress in this same dialog: it polls the
// operation progress endpoint until the operation finishes.
export default {
  name: "AppBackupRestoreDialog",
  emits: ["started", "settled", "saved"],
  data() {
    return {
      visible: false,
      phase: "idle",
      operation: "backup",
      appID: 0,
      appName: "",
      appVersion: "",
      tab: "backup",
      backups: [],
      selectedID: 0,
      confirmDeleteID: 0,
      progress: { state: "", step: "", percent: -1, detail: "", error: "" },
      timer: null,
      cancelRequested: false,
      autoBackup: { mode: "", interval_days: 7, keep: 3 },
      autoBackupSaved: false,
    };
  },
  computed: {
    isBusy() {
      return this.phase === "running";
    },
    backupSteps() {
      return ["prepare", "scan", "backup", "pack"];
    },
    restoreSteps() {
      return ["prepare", "restore"];
    },
    // selectedVersionMismatch reports whether the picked backup was taken from
    // a different version of the app than the one installed now. Restoring
    // such data can leave the app unable to read it.
    selectedVersionMismatch() {
      const backup = this.backups.find((b) => b.id === this.selectedID);
      if (!backup || !backup.app_version || !this.appVersion) return null;
      if (backup.app_version === this.appVersion) return null;
      return { from: backup.app_version, to: this.appVersion };
    },
    runningTitle() {
      if (this.operation === "backup") {
        return this.$t("home.dialog.operation.backup_title", { name: this.appName });
      }
      return this.$t("home.dialog.operation.restore_title", { name: this.appName });
    },
  },
  beforeUnmount() {
    this.stopPolling();
  },
  methods: {
    open(options) {
      this.appID = options.appID;
      this.appName = options.appName || "";
      this.appVersion = options.appVersion || "";
      this.phase = "idle";
      this.operation = "backup";
      this.tab = "backup";
      this.backups = [];
      this.selectedID = 0;
      this.confirmDeleteID = 0;
      this.progress = { state: "", step: "", percent: -1, detail: "", error: "" };
      this.cancelRequested = false;
      // An app that never had the setting has zero values: offer the defaults.
      const auto = options.autoBackup || {};
      this.autoBackup = {
        mode: auto.mode || "",
        interval_days: auto.interval_days || 7,
        keep: auto.keep || 3,
      };
      this.autoBackupSaved = false;
      this.visible = true;
      this.loadBackups();
    },
    saveAutoBackup() {
      this.autoBackupSaved = false;
      api
        .setAppAutoBackup(this.appID, this.autoBackup)
        .then(() => {
          this.autoBackupSaved = true;
          this.$emit("saved");
        })
        .catch(() => {
          // The request helper already shows the error.
        });
    },
    loadBackups() {
      api.getAppBackups(this.appID).then((res) => {
        this.backups = res.data || [];
        if (!this.backups.some((b) => b.id === this.selectedID)) {
          this.selectedID = this.backups.length ? this.backups[0].id : 0;
        }
      });
    },
    close() {
      this.stopPolling();
      this.visible = false;
      this.confirmDeleteID = 0;
    },
    startBackup() {
      this.begin("backup");
    },
    startRestore() {
      if (!this.selectedID) return;
      this.begin("restore");
    },
    begin(operation) {
      this.operation = operation;
      this.phase = "running";
      this.progress = { state: "queued", step: "queued", percent: -1, detail: "", error: "" };
      this.cancelRequested = false;
      this.$emit("started", { appID: this.appID, operation });
      const request =
        operation === "backup"
          ? api.backupApp(this.appID)
          : api.restoreApp(this.appID, this.selectedID);
      request.then(() => this.startPolling()).catch((err) => this.fail(err));
    },
    startPolling() {
      this.stopPolling();
      this.poll();
      this.timer = setInterval(this.poll, 1000);
    },
    stopPolling() {
      if (this.timer) {
        clearInterval(this.timer);
        this.timer = null;
      }
    },
    poll() {
      api
        .getOperationProgress(this.appID)
        .then((res) => {
          if (res.data) this.applyProgress(res.data);
        })
        .catch(() => {
          // A transient poll failure: the next poll will try again.
        });
    },
    applyProgress(p) {
      if (this.phase !== "running") return;
      if (p.operation && p.operation !== this.operation) return;
      this.progress = p;
      if (p.state === "success") {
        this.stopPolling();
        this.phase = "done";
        if (this.operation === "backup") this.loadBackups();
        this.$emit("settled", { appID: this.appID, operation: this.operation, success: true });
      } else if (p.state === "error") {
        this.stopPolling();
        this.phase = "error";
        this.$emit("settled", { appID: this.appID, operation: this.operation, success: false });
      } else if (p.state === "canceled") {
        this.stopPolling();
        this.phase = "canceled";
        this.$emit("settled", { appID: this.appID, operation: this.operation, success: false });
      }
    },
    fail(err) {
      this.stopPolling();
      this.phase = "error";
      this.progress = { ...this.progress, error: (err && err.message) || "" };
      this.$emit("settled", { appID: this.appID, operation: this.operation, success: false });
    },
    cancelOperation() {
      if (this.cancelRequested) return;
      this.cancelRequested = true;
      api.cancelOperation(this.appID).catch(() => {
        this.cancelRequested = false;
      });
    },
    stepState(step, i, list, operation) {
      if (this.operation !== operation) return "pending";
      if (this.phase === "idle") return "pending";
      if (this.phase === "done") return "done";
      const current = list.indexOf(this.progress.step);
      if (current < 0) return "pending";
      if (i < current) return "done";
      if (i === current) {
        return this.phase === "error" || this.phase === "canceled" ? "error" : "active";
      }
      return "pending";
    },
    stepLabel(step) {
      const key = "home.dialog.operation.step." + step;
      return this.$t(key);
    },
    downloadUrl(backup) {
      return `api/apps/${this.appID}/backups/${backup.id}/download`;
    },
    deleteBackup(backup) {
      if (this.confirmDeleteID !== backup.id) {
        this.confirmDeleteID = backup.id;
        return;
      }
      this.confirmDeleteID = 0;
      api.deleteAppBackup(this.appID, backup.id).then(() => {
        this.loadBackups();
      });
    },
    formatDate(value) {
      return dayjs(value).format("YYYY-MM-DD HH:mm:ss");
    },
    formatSize(bytes) {
      if (!bytes) return "0 B";
      if (bytes < 1024) return `${bytes} B`;
      if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
      if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
      return `${(bytes / 1024 / 1024 / 1024).toFixed(1)} GB`;
    },
  },
};
</script>

<style scoped>
.modal .modal-box.atv-backup-restore-dialog {
  width: min(580px, calc(100vw - 24px));
  max-width: 580px;
}
.atv-restore-list {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
  margin: 0.75rem 0;
  max-height: 50vh;
  overflow-y: auto;
}
.atv-operation-steps {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
  margin: 0.75rem 0;
}
.atv-operation-step {
  display: flex;
  align-items: flex-start;
  gap: 0.5rem;
}
.atv-operation-step-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 1.25rem;
  height: 1.25rem;
  flex: none;
}
.atv-operation-step-done {
  color: var(--fallback-su, oklch(var(--su)));
}
.atv-operation-step-error {
  color: var(--fallback-er, oklch(var(--er)));
}
.atv-operation-step-body {
  flex: 1;
  min-width: 0;
}
.atv-operation-progress {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}
/* One line: a scan path is shortened on the host, and this keeps any other
   detail from wrapping the step. */
.atv-operation-detail {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.atv-operation-result {
  margin-top: 0.5rem;
}
.atv-restore-warning {
  margin: 0.5rem 0;
  font-size: 0.8125rem;
}
.atv-operation-error {
  display: block;
  width: 100%;
  min-width: 0;
  max-height: 40vh;
  overflow-y: auto;
  text-align: left;
  overflow-wrap: anywhere;
  word-break: break-word;
}
</style>
