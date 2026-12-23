<template>
  <div class="atv-account-page max-w-screen-lg mx-auto">
    <div class="flex justify-between items-center mb-4 px-1">
      <h4 class="m-0">{{ $t("account.heading.apple_accounts") }}</h4>
      <button type="button" class="btn btn-primary btn-sm atv-toolbar-btn" @click="showLoginDialog">
        <PersonIcon class="w-4 h-4 mr-1" />
        {{ $t("install.login_modal.button.add_account") }}
      </button>
    </div>
    <div>
      <table class="table w-full atv-responsive-table atv-account-table">
        <thead>
          <tr>
            <th>{{ $t("account.table.header.account") }}</th>
            <th>{{ $t("account.table.header.status") }}</th>
            <th>{{ $t("home.table.header.operate") }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="loading" class="atv-state-row">
            <td colspan="3" class="text-center">
              <span class="loading loading-spinner loading-md"></span>
            </td>
          </tr>
          <template v-else>
            <tr v-for="(account, email) in accounts" :key="email">
              <td class="atv-account-identity break-all">
                <template v-if="account.nickname">
                  <div class="font-semibold">{{ account.nickname }}</div>
                  <div class="text-sm opacity-70">{{ email }}</div>
                </template>
                <template v-else>{{ email }}</template>
              </td>
              <td class="atv-field" :data-label="$t('account.table.header.status')"><span class="atv-status" :class="statusClass(account.status)">{{ statusLabel(account.status) }}</span></td>
              <td class="atv-action-cell">
                <div class="atv-account-action-row">
                <button v-if="account.status === 'invalid'" type="button" class="btn btn-sm btn-primary atv-account-action"
                  @click="showLoginDialog(email)">{{ $t("account.table.button.relogin") }}</button>
                <button type="button" class="btn btn-sm btn-ghost atv-account-action"
                  @click="openNicknameModal(email, account.nickname)">{{ $t("account.table.button.nickname") }}</button>
                <button type="button" class="btn btn-sm btn-ghost atv-account-action" @click="openCertModal(email)">{{
                  $t("account.table.button.certificate")
                }}</button>
                <button type="button" class="btn btn-sm btn-ghost atv-account-action"
                  @click="openDeviceModal(email)">{{ $t("account.table.button.devices") }}</button>
                <button type="button" class="btn btn-sm btn-ghost atv-account-action"
                  @click="openAppIDModal(email)">{{ $t("account.table.button.app_ids") }}</button>
                <Popper placement="top" arrow="true">
                  <template #content="{ close }">
                    <div class="flex flex-col gap-y-2">
                      <div class="py-2">
                        {{
                          $t("account.dialog.logout_confirm.title", {
                            name: accountLabel(email, account.nickname),
                          })
                        }}
                      </div>
                      <div class="flex gap-x-2 justify-end items-center">
                        <button type="button" class="btn btn-ghost btn-sm" @click="close">{{
                            $t("home.dialog.delete_confirm.button.cancel")
                          }}</button>
                        <button
                          class="btn btn-primary btn-xs"
                          @click="logoutAccount(email, close)"
                        >
                          {{ $t("home.dialog.delete_confirm.button.confirm") }}
                        </button>
                      </div>
                    </div>
                  </template>
                  <button type="button" class="btn btn-sm btn-ghost atv-account-action atv-account-action--danger">{{
                    $t("account.table.button.logout")
                  }}</button>
                </Popper>
                </div>
              </td>
            </tr>
            <tr v-if="Object.keys(accounts).length === 0" class="atv-state-row">
              <td colspan="3" class="text-center">
                {{ $t("account.table.empty") }}
              </td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>

    <SigningIdentities />

    <!-- Certificate Modal -->
    <dialog
      id="cert_modal"
      class="modal"
      :class="{ 'modal-open': showCertModal }"
    >
      <div class="modal-box w-11/12 max-w-5xl">
        <h3 class="font-bold text-lg mb-4">
          {{ $t("certificate.modal.title", { email: currentAccountEmail }) }}
        </h3>

        <table class="table w-full atv-responsive-table atv-cert-table">
          <thead>
            <tr>
              <th>{{ $t("certificate.table.header.name") }}</th>
              <th>{{ $t("certificate.table.header.machine_name") }}</th>
              <th class="hidden md:table-cell">
                {{ $t("account.table.header.status") }}
              </th>
              <th>{{ $t("home.table.header.operate") }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="certLoading" class="atv-state-row">
              <td colspan="4" class="text-center">
                <span class="loading loading-spinner loading-md"></span>
              </td>
            </tr>
            <template v-else>
              <tr v-for="cert in certificates" :key="cert.serialNumber">
                <td class="break-all">
                  <div class="font-bold">
                    {{ cert.name }}
                    <span v-if="cert.inUse" class="text-sm opacity-50"
                      >(atvloadly)</span
                    >
                  </div>
                  <div class="text-sm opacity-50">
                    ({{ cert.serialNumber }})
                  </div>
                </td>
                <td class="atv-field" :data-label="$t('certificate.table.header.machine_name')">{{ cert.machineName }}</td>
                <td class="hidden md:table-cell atv-field" :data-label="$t('account.table.header.status')"><span class="atv-status" :class="statusClass(cert.status)">{{ statusLabel(cert.status) }}</span></td>
                <td class="atv-action-cell">
                  <div class="atv-account-action-row">
                  <button type="button" class="btn btn-sm btn-ghost atv-account-action"
                    @click="openExportModal(cert)"
                    :disabled="!cert.inUse">{{ $t("certificate.table.button.export") }}</button>
                  <Popper placement="top" arrow="true">
                    <template #content="{ close }">
                      <div class="flex flex-col gap-y-2">
                        <div class="py-2">
                          {{
                            $t("certificate.dialog.revoke_confirm.title", {
                              serial: cert.machineName,
                            })
                          }}
                        </div>
                        <div class="flex gap-x-2 justify-end items-center">
                          <button type="button" class="btn btn-ghost btn-sm" @click="close">{{
                              $t("home.dialog.delete_confirm.button.cancel")
                            }}</button>
                          <button
                            class="btn btn-primary btn-xs"
                            @click="revokeCertificate(cert.serialNumber, close)"
                          >
                            {{
                              $t("home.dialog.delete_confirm.button.confirm")
                            }}
                          </button>
                        </div>
                      </div>
                    </template>
                    <button type="button" class="btn btn-sm btn-ghost atv-account-action atv-account-action--danger">{{
                      $t("certificate.table.button.revoke")
                    }}</button>
                  </Popper>
                  </div>
                </td>
              </tr>
              <tr v-if="certificates.length === 0" class="atv-state-row">
                <td colspan="4" class="text-center">
                  {{ $t("certificate.no_certificates") }}
                </td>
              </tr>
            </template>
          </tbody>
        </table>

        <div class="modal-action">
          <button class="btn btn-primary" @click="triggerImport">
            {{ $t("certificate.button.import") }}
          </button>
          <button class="btn" @click="showCertModal = false">
            {{ $t("common.button.close") }}
          </button>
        </div>
        <input
          type="file"
          ref="certFileInput"
          class="hidden"
          accept=".p12"
          @change="onCertFileSelected"
        />
      </div>
    </dialog>

    <!-- Device Modal -->
    <dialog
      id="device_modal"
      class="modal"
      :class="{ 'modal-open': showDeviceModal }"
    >
      <div class="modal-box w-11/12 max-w-5xl">
        <h3 class="font-bold text-lg mb-4">
          {{ $t("device.modal.title", { email: currentAccountEmail }) }}
        </h3>

        <table class="table w-full atv-responsive-table atv-device-table">
          <thead>
            <tr>
              <th>{{ $t("device.table.header.name") }}</th>
              <th class="hidden md:table-cell">
                {{ $t("device.table.header.udid") }}
              </th>
              <th>{{ $t("device.table.header.platform") }}</th>
              <th>{{ $t("home.table.header.operate") }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="deviceLoading" class="atv-state-row">
              <td colspan="4" class="text-center">
                <span class="loading loading-spinner loading-md"></span>
              </td>
            </tr>
            <template v-else>
              <tr v-for="dev in devices" :key="dev.deviceId">
                <td class="atv-device-identity">
                  <div class="font-bold">{{ dev.name }}</div>
                  <div class="text-sm opacity-50">({{ dev.deviceId }})</div>
                </td>
                <td class="hidden md:table-cell break-all">
                  {{ dev.deviceNumber }}
                </td>
                <td class="atv-field" :data-label="$t('device.table.header.platform')">{{ dev.deviceClass }}</td>
                <td class="atv-action-cell">
                  <Popper placement="top" arrow="true">
                    <template #content="{ close }">
                      <div class="flex flex-col gap-y-2">
                        <div class="py-2">
                          {{
                            $t("home.dialog.delete_confirm.title", {
                              name: dev.name,
                            })
                          }}
                        </div>
                        <div class="flex gap-x-2 justify-end items-center">
                          <button type="button" class="btn btn-ghost btn-sm" @click="close">{{
                              $t("home.dialog.delete_confirm.button.cancel")
                            }}</button>
                          <button
                            class="btn btn-primary btn-xs"
                            @click="deleteDevice(dev.deviceId, close)"
                          >
                            {{
                              $t("home.dialog.delete_confirm.button.confirm")
                            }}
                          </button>
                        </div>
                      </div>
                    </template>
                    <button type="button" class="btn btn-sm btn-ghost atv-account-action atv-account-action--danger">{{
                      $t("home.table.button.delete")
                    }}</button>
                  </Popper>
                </td>
              </tr>
              <tr v-if="devices.length === 0" class="atv-state-row">
                <td colspan="4" class="text-center">
                  {{ $t("device.table.empty") }}
                </td>
              </tr>
            </template>
          </tbody>
        </table>

        <div class="modal-action">
          <button class="btn" @click="showDeviceModal = false">
            {{ $t("common.button.close") }}
          </button>
        </div>
      </div>
    </dialog>

    <!-- App ID Modal -->
    <dialog
      id="app_id_modal"
      class="modal"
      :class="{ 'modal-open': showAppIDModal }"
    >
      <div class="modal-box w-11/12 max-w-5xl">
        <h3 class="font-bold text-lg mb-4">
          {{ $t("app_id.modal.title", { email: currentAccountEmail }) }}
        </h3>

        <div v-if="appIDLoading" class="text-center py-4">
          <span class="loading loading-spinner loading-md"></span>
        </div>
        <template v-else-if="appIDs">
          <p v-if="appIDs.available_quantity != null" class="mb-4">
            {{
              $t("app_id.available", {
                available: appIDs.available_quantity,
                max: appIDs.max_quantity ?? "—",
              })
            }}
          </p>

          <h4 class="font-bold mb-2">{{ $t("app_id.heading.apps") }}</h4>
          <table class="table w-full atv-responsive-table mb-6">
            <thead>
              <tr>
                <th>{{ $t("home.table.header.app") }}</th>
                <th>{{ $t("app_id.table.header.count") }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="app in appIDs.apps" :key="app.installed_app_id">
                <td>
                  <div class="font-bold">{{ app.name }}</div>
                  <div class="text-sm opacity-50">{{ app.device }}</div>
                </td>
                <td class="atv-field" :data-label="$t('app_id.table.header.count')">{{ app.count }}</td>
              </tr>
              <tr v-if="appIDs.apps.length === 0" class="atv-state-row">
                <td colspan="2" class="text-center">{{ $t("app_id.table.no_apps") }}</td>
              </tr>
            </tbody>
          </table>

          <h4 class="font-bold mb-2">{{ $t("app_id.heading.app_ids") }}</h4>
          <table class="table w-full atv-responsive-table atv-app-id-table">
            <thead>
              <tr>
                <th>{{ $t("app_id.table.header.app_id") }}</th>
                <th>{{ $t("app_id.table.header.used_by") }}</th>
                <th>{{ $t("app_id.table.header.expiration") }}</th>
                <th>{{ $t("home.table.header.operate") }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="appID in appIDs.app_ids" :key="appID.id">
                <td class="break-all">
                  <div class="font-bold">{{ appID.name || appID.identifier }}</div>
                  <div class="text-sm opacity-50">{{ appID.identifier }}</div>
                </td>
                <td class="atv-field" :data-label="$t('app_id.table.header.used_by')">{{ appIDOwners(appID) }}</td>
                <td class="atv-field" :data-label="$t('app_id.table.header.expiration')">{{ formatDate(appID.expiration_date) }}</td>
                <td class="atv-action-cell">
                  <button
                    type="button"
                    class="btn btn-sm btn-ghost atv-account-action atv-account-action--danger"
                    :disabled="deletingAppID !== ''"
                    @click="confirmDeleteAppID(appID)"
                  >
                    <span v-if="deletingAppID === appID.id" class="loading loading-spinner loading-xs"></span>
                    <template v-else>{{ $t("app_id.delete.button") }}</template>
                  </button>
                </td>
              </tr>
              <tr v-if="appIDs.app_ids.length === 0" class="atv-state-row">
                <td colspan="4" class="text-center">{{ $t("app_id.table.empty") }}</td>
              </tr>
            </tbody>
          </table>
        </template>

        <div class="modal-action">
          <button class="btn" @click="showAppIDModal = false">
            {{ $t("common.button.close") }}
          </button>
        </div>
      </div>
    </dialog>

    <!-- App ID Delete Confirmation -->
    <dialog
      id="app_id_delete_modal"
      class="modal"
      :class="{ 'modal-open': pendingDeleteAppID !== null }"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg">{{ $t("app_id.delete.title") }}</h3>
        <p class="py-4">{{ $t("app_id.delete.confirm") }}</p>
        <p class="pb-4">
          <code class="break-all">{{ pendingDeleteAppID?.identifier }}</code>
        </p>
        <p class="pb-4 text-sm opacity-70">{{ $t("app_id.delete.note") }}</p>
        <div class="modal-action">
          <button class="btn" :disabled="deletingAppID !== ''" @click="pendingDeleteAppID = null">
            {{ $t("app_id.delete.cancel") }}
          </button>
          <button class="btn btn-error" :disabled="deletingAppID !== ''" @click="deleteAppID">
            {{ $t("app_id.delete.button") }}
          </button>
        </div>
      </div>
    </dialog>

    <dialog
      id="import_modal"
      class="modal"
      :class="{ 'modal-open': showImportModal }"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg mb-4">
          {{ $t("certificate.modal.import_title") }}
        </h3>
        <p class="py-2 text-sm opacity-70" v-if="selectedCertFile">
          {{
            $t("certificate.import.file_selected", {
              name: selectedCertFile ? selectedCertFile.name : "",
            })
          }}
        </p>
        <div class="form-control w-full">
          <label class="label">
            <span class="label-text">{{
              $t("certificate.import_form.password_label")
            }}</span>
          </label>
          <input
            type="password"
            v-model="importPassword"
            :placeholder="$t('certificate.import_form.password_placeholder')"
            class="input input-bordered w-full"
            @keyup.enter="doImportCertificate"
          />
        </div>
        <div class="modal-action">
          <button class="btn" @click="closeImportModal">
            {{ $t("home.dialog.delete_confirm.button.cancel") }}
          </button>
          <button class="btn btn-primary" @click="doImportCertificate">
            {{ $t("home.dialog.delete_confirm.button.confirm") }}
          </button>
        </div>
      </div>
    </dialog>

    <dialog
      id="nickname_modal"
      class="modal"
      :class="{ 'modal-open': showNicknameModal }"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg mb-1">{{ $t("account.nickname.title") }}</h3>
        <p class="text-sm opacity-70 break-all mb-4">{{ nicknameEmail }}</p>
        <div class="form-control w-full">
          <input
            type="text"
            v-model="nicknameInput"
            :maxlength="maxNicknameLength"
            :placeholder="$t('account.nickname.placeholder')"
            class="input input-bordered w-full"
            @keyup.enter="saveNickname"
          />
          <label class="label">
            <span class="label-text-alt opacity-70">{{ $t("account.nickname.hint") }}</span>
          </label>
        </div>
        <div class="modal-action">
          <button class="btn" :disabled="savingNickname" @click="showNicknameModal = false">
            {{ $t("home.dialog.delete_confirm.button.cancel") }}
          </button>
          <button class="btn btn-primary" :disabled="savingNickname" @click="saveNickname">
            <span class="loading loading-spinner loading-xs" v-show="savingNickname"></span>
            {{ $t("account.nickname.save") }}
          </button>
        </div>
      </div>
    </dialog>

    <!-- Export Modal -->
    <dialog
      id="export_modal"
      class="modal"
      :class="{ 'modal-open': showExportModal }"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg mb-4">
          {{ $t("certificate.modal.export_title") }}
        </h3>
        <div class="form-control w-full">
          <label class="label">
            <span class="label-text">{{
              $t("certificate.export_form.password_label")
            }}</span>
          </label>
          <input
            type="password"
            v-model="exportPassword"
            :placeholder="$t('certificate.export_form.password_placeholder')"
            class="input input-bordered w-full"
          />
        </div>
        <div class="modal-action">
          <button class="btn" @click="showExportModal = false">
            {{ $t("home.dialog.delete_confirm.button.cancel") }}
          </button>
          <button class="btn btn-primary" @click="doExportCertificate">
            {{ $t("home.dialog.delete_confirm.button.confirm") }}
          </button>
        </div>
      </div>
    </dialog>


    <Login ref="loginModal" @success="fetchData" />
  </div>
</template>

<script setup>
import PersonIcon from "@/assets/icons/person.badge.plus.svg";
</script>
<script>
import api from "@/api/api";
import dayjs from "dayjs";
import { toast } from "vue3-toastify";
import Login from "@/components/Login.vue";
import SigningIdentities from "@/page/account/SigningIdentities.vue";
import { accountLabel, MAX_ACCOUNT_NICKNAME_LENGTH } from "@/utils/utils";

export default {
  name: "Account",
  components: { Login, SigningIdentities },
  data() {
    return {
      accounts: {},
      loading: false,
      showNicknameModal: false,
      nicknameEmail: "",
      nicknameInput: "",
      savingNickname: false,
      maxNicknameLength: MAX_ACCOUNT_NICKNAME_LENGTH,
      showCertModal: false,
      currentAccountEmail: "",
      certificates: [],
      certLoading: false,
      showDeviceModal: false,
      devices: [],
      deviceLoading: false,
      showAppIDModal: false,
      appIDs: null,
      appIDLoading: false,
      // The App ID the confirmation dialog asks about, null when it is closed.
      pendingDeleteAppID: null,
      // The id of the App ID being deleted: its row shows a spinner and the
      // buttons are disabled until the engine answers.
      deletingAppID: "",
      showExportModal: false,
      exportPassword: "",
      exportingCert: null,
      showImportModal: false,
      importPassword: "",
      selectedCertFile: null,
    };
  },
  created() {
    this.fetchData();
  },
  methods: {
    accountLabel,
    openNicknameModal(email, nickname) {
      this.nicknameEmail = email;
      this.nicknameInput = nickname || "";
      this.showNicknameModal = true;
    },
    saveNickname() {
      if (this.savingNickname) return;
      this.savingNickname = true;
      api
        .setAccountNickname({ email: this.nicknameEmail, nickname: this.nicknameInput })
        .then((res) => {
          if (res.data) {
            toast.success(this.$t("account.nickname.toast.saved"));
            this.showNicknameModal = false;
            this.fetchData();
          } else {
            toast.error(this.$t("account.nickname.toast.failed"));
          }
        })
        .finally(() => {
          this.savingNickname = false;
        });
    },
    statusLabel(status) {
      const value = String(status ?? "").trim();
      const key = value.toLowerCase();
      if (key === "valid" || key === "invalid") {
        return this.$t(`account.status_labels.${key}`);
      }
      return value || "—";
    },
    statusClass(status) {
      const key = String(status ?? "").trim().toLowerCase();
      if (key === "valid") return "atv-status--valid";
      if (key === "invalid") return "atv-status--invalid";
      return "";
    },
    fetchData() {
      this.loading = true;
      api
        .getAccounts()
        .then((res) => {
          this.accounts = res.data || {};
        })
        .finally(() => {
          this.loading = false;
        });
    },
    logoutAccount(email, close) {
      let _this = this;
      api.logoutAccount({ email: email }).then((res) => {
        if (res.data) {
          toast.success(_this.$t("account.toast.logout_success"));
          _this.fetchData();
        } else {
          toast.error(_this.$t("account.toast.logout_failed"));
        }
      });
      close?.();
    },
    openCertModal(email) {
      this.currentAccountEmail = email;
      this.showCertModal = true;
      this.fetchCertificates(email);
    },
    fetchCertificates(email) {
      this.certLoading = true;
      api
        .getCertificates({ email: email })
        .then((res) => {
          this.certificates = res.data || [];
        })
        .finally(() => {
          this.certLoading = false;
        });
    },
    revokeCertificate(serialNumber, close) {
      let _this = this;
      api
        .revokeCertificate({
          email: this.currentAccountEmail,
          serialNumber: serialNumber,
        })
        .then((res) => {
          if (res.data) {
            toast.success(_this.$t("certificate.toast.revoke_success"));
            _this.fetchCertificates(_this.currentAccountEmail);
          } else {
            toast.error(_this.$t("certificate.toast.revoke_failed"));
          }
        });
      close?.();
    },
    openDeviceModal(email) {
      this.currentAccountEmail = email;
      this.showDeviceModal = true;
      this.fetchDevices(email);
    },
    fetchDevices(email) {
      this.deviceLoading = true;
      api
        .getAccountDevices({ email: email })
        .then((res) => {
          this.devices = res.data || [];
        })
        .finally(() => {
          this.deviceLoading = false;
        });
    },
    deleteDevice(deviceId, close) {
      let _this = this;
      api
        .deleteAccountDevice({
          email: this.currentAccountEmail,
          deviceId: deviceId,
        })
        .then((res) => {
          if (res.data) {
            toast.success(_this.$t("device.toast.delete_success"));
            _this.fetchDevices(_this.currentAccountEmail);
          } else {
            toast.error(_this.$t("device.toast.delete_failed"));
          }
        });
      close?.();
    },
    openAppIDModal(email) {
      this.currentAccountEmail = email;
      this.appIDs = null;
      this.showAppIDModal = true;
      this.fetchAppIDs(email);
    },
    fetchAppIDs(email) {
      this.appIDLoading = true;
      return api
        .getAccountAppIDs({ email: email })
        .then((res) => {
          this.appIDs = res.data || null;
        })
        .finally(() => {
          this.appIDLoading = false;
        });
    },
    // confirmDeleteAppID opens the confirmation of a deletion. Deleting an App
    // ID cannot be undone, and an app that still needs it registers a new one
    // on its next install.
    confirmDeleteAppID(appID) {
      this.pendingDeleteAppID = appID;
    },
    // deleteAppID removes the App ID the confirmation dialog shows and reads
    // the account again, so the budget and the list reflect it.
    deleteAppID() {
      const appID = this.pendingDeleteAppID;
      if (!appID || this.deletingAppID !== "") {
        return;
      }
      this.deletingAppID = appID.id;
      api
        .deleteAppID({ email: this.currentAccountEmail, app_id_id: appID.id })
        .then(() => {
          toast.success(this.$t("app_id.toast.delete_success"));
          this.pendingDeleteAppID = null;
          this.fetchAppIDs(this.currentAccountEmail);
        })
        .catch((err) => {
          toast.error(err?.message || this.$t("app_id.toast.delete_failed"));
        })
        .finally(() => {
          this.deletingAppID = "";
        });
    },
    appIDOwners(appID) {
      const ids = appID.installed_app_ids || [];
      if (ids.length === 0) return this.$t("app_id.table.unknown_owner");
      const names = this.appIDs.apps
        .filter((app) => ids.includes(app.installed_app_id))
        .map((app) => app.name);
      return [...new Set(names)].join(", ");
    },
    formatDate(value) {
      return value ? dayjs(value).format("YYYY-MM-DD") : "—";
    },
    openExportModal(cert) {
      this.exportingCert = cert;
      this.exportPassword = "";
      this.showExportModal = true;
    },
    doExportCertificate() {
      if (!this.exportPassword) {
        toast.error(this.$t("certificate.toast.export_password_required"));
        return;
      }

      const toastId = toast.loading(this.$t("common.loading") || "Loading...");

      api
        .exportCertificate({
          email: this.currentAccountEmail,
          password: this.exportPassword,
          // teamId: ...
        })
        .then((response) => {
          const url = window.URL.createObjectURL(new Blob([response.data]));
          const link = document.createElement("a");
          link.href = url;
          link.setAttribute(
            "download",
            `atvloadly_${this.currentAccountEmail}.p12`
          );
          document.body.appendChild(link);
          link.click();
          link.remove();

          toast.update(toastId, {
            render: this.$t("certificate.toast.export_success"),
            type: "success",
            isLoading: false,
            autoClose: 3000,
          });
          this.showExportModal = false;
        })
        .catch((err) => {
          toast.update(toastId, {
            render:
              err?.message || this.$t("certificate.toast.export_failed"),
            type: "error",
            isLoading: false,
            autoClose: 3000,
          });
        });
    },
    triggerImport() {
      this.$refs.certFileInput.click();
    },
    onCertFileSelected(e) {
      const files = e.target.files;
      if (files.length > 0) {
        this.selectedCertFile = files[0];
        this.importPassword = "";
        this.showImportModal = true;
      }
      // Reset input so same file can be selected again if needed
      e.target.value = "";
    },
    closeImportModal() {
      this.showImportModal = false;
      this.selectedCertFile = null;
      this.importPassword = "";
    },
    doImportCertificate() {
      if (!this.importPassword) {
        // Optionally prompt, but empty password might be valid for some p12?
        // Usually not. Assuming required as per prompt "prompt for password".
        // Use toast if empty? Or just let it try.
      }

      if (!this.selectedCertFile) return;

      const toastId = toast.loading(this.$t("common.loading"));

      const formData = new FormData();
      formData.append("email", this.currentAccountEmail);
      formData.append("password", this.importPassword);
      formData.append("file", this.selectedCertFile);

      api
        .importCertificate(formData)
        .then((res) => {
          if (res.data) {
            toast.update(toastId, {
              render: this.$t("certificate.toast.import_success"),
              type: "success",
              isLoading: false,
              autoClose: 3000,
            });
            this.closeImportModal();
            this.fetchCertificates(this.currentAccountEmail);
          } else {
            toast.update(toastId, {
              render: this.$t("certificate.toast.import_failed"),
              type: "error",
              isLoading: false,
              autoClose: 3000,
            });
          }
        })
        .catch((err) => {
          toast.update(toastId, {
            render: err.message || "Import failed",
            type: "error",
            isLoading: false,
            autoClose: 3000,
          });
        });
    },

    // showLoginDialog opens the login dialog, prefilled with email when an
    // existing account logs in again.
    showLoginDialog(email = "") {
      this.$refs.loginModal.show(typeof email === "string" ? email : "");
    },
  },
};
</script>

<style lang="postcss" scoped>
.headline {
  @apply prose mb-2;
}

.empty {
  background-image: repeating-linear-gradient(
    45deg,
    hsl(var(--b1)),
    hsl(var(--b1)) 13px,
    hsl(var(--b2)) 13px,
    hsl(var(--b2)) 14px
  );
  @apply border-base-300 bg-base-100 rounded-b-box flex min-h-[6rem] flex-wrap items-center justify-center gap-2 overflow-x-hidden border bg-cover bg-top p-4;
}

:deep(.popper) {
  background: var(--atv-surface);
  padding: 12px 14px;
  border-radius: 12px;
  border: 1px solid var(--atv-border);
  box-shadow: var(--atv-menu-shadow);
  color: var(--atv-ink);
  word-break: break-all;
  text-align: justify;
  min-width: 150px;
}

:deep(.popper:hover),
:deep(.popper:hover > #arrow::before) {
  background: var(--atv-surface);
}

:deep(.popper #arrow::before) {
  background: var(--atv-surface);
}

a[disabled],
.link[disabled],
a[aria-disabled="true"],
.link[aria-disabled="true"] {
  pointer-events: none;
  opacity: 0.5;
  cursor: not-allowed;
  color: var(--atv-muted) !important;
  text-decoration: none;
}

a[disabled]:hover,
.link[disabled]:hover,
a[aria-disabled="true"]:hover,
.link[aria-disabled="true"]:hover {
  text-decoration: none;
}
</style>
