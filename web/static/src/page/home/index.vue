<template>
  <div class="home-page">
    <!-- The two-column grid (device column + installed apps). The phone drawer
         is provided globally by the layout, so the page always renders both
         columns here; on phones the device column is simply off-canvas inside
         the drawer. -->
    <div class="xl:flex xl:flex-row xl:gap-x-12">
      <div class="home-device-col xl:basis-3/12 min-w-0 flex gap-x-16 flex-col gap-y-8 mb-8 xl:mb-0">
        <AppSidebar
          mode="desktop"
          :devices="homeShell.devices"
          :services="homeShell.services"
          :forget-confirm-id="homeShell.forgetConfirmId"
          @select-device="installIpa"
          @forget-device="forgetDevice"
          @forget-reset="homeShell.forgetConfirmId = null"
        />
      </div>

      <div class="xl:basis-9/12 min-w-0 flex-1 flex flex-col gap-y-2">
        <div class="flex items-center justify-between gap-x-2">
          <h4>{{ $t("home.heading.installed_app") }}</h4>
          <button
            type="button"
            class="btn btn-sm btn-ghost gap-x-2"
            v-if="hasTrackedApps"
            :disabled="checkingUpdates"
            @click="checkUpdates"
          >
            <span class="loading loading-spinner loading-xs" v-if="checkingUpdates"></span>
            <span class="w-4 h-4" v-else><RefreshIcon /></span>
            {{ $t("home.source.check_updates") }}
          </button>
        </div>
        <div class="overflow-x-auto min-w-0 max-w-full">
          <table class="table table-auto static">
            <!-- head -->
            <thead>
              <tr>
                <th>{{ $t("home.table.header.app") }}</th>
                <th @click="toggleSort('device')" class="cursor-pointer select-none">
                  <div class="flex items-center gap-x-1">
                    {{ $t("home.table.header.device") }}
                    <span v-if="sortKey != 'device'" class="text-xs">⇅</span>
                    <span v-if="sortKey == 'device'" class="text-xs">{{ sortOrder == 'asc' ? '▲' : '▼' }}</span>
                  </div>
                </th>
                <th @click="toggleSort('account')" class="cursor-pointer select-none">
                  <div class="flex items-center gap-x-1">
                    {{ $t("home.table.header.account") }}
                    <span v-if="sortKey != 'account'" class="text-xs">⇅</span>
                    <span v-if="sortKey == 'account'" class="text-xs">{{ sortOrder == 'asc' ? '▲' : '▼' }}</span>
                  </div>
                </th>
                <th @click="toggleSort('expired_date')" class="cursor-pointer select-none">
                  <div class="flex items-center gap-x-1">
                    {{ $t("home.table.header.expired_date") }}
                    <span v-if="sortKey != 'expired_date'" class="text-xs">⇅</span>
                    <span v-if="sortKey == 'expired_date'" class="text-xs">{{ sortOrder == 'asc' ? '▲' : '▼' }}</span>
                  </div>
                </th>
                <th>{{ $t("home.table.header.operate") }}</th>
              </tr>
            </thead>
            <tbody>
              <!-- row 1 -->
              <tr class="hover" v-for="item in sortedList" v-bind:key="item.ID">
                <td>
                  <div
                    class="flex items-center gap-x-2 atv-app-cell"
                    :class="{ 'atv-app-deactivated': item.deactivated }"
                  >
                    <div class="indicator">
                      <div
                        class="tooltip tooltip-right indicator-item atv-indicator-tip"
                        :data-tip="indicatorTip(item)"
                        v-if="indicatorTip(item)"
                      >
                        <span class="badge badge-warning">!</span>
                      </div>
                      <span
                        v-else-if="!item.deactivated && (!item.refreshed_result || sourceWarning(item))"
                        class="indicator-item badge badge-warning"
                        >!</span
                      >
                      <div class="inline-flex">
                        <div
                          class="atv-app-icon relative flex items-center justify-center"
                          :class="{ 'atv-app-icon--ios': isIOSApp(item) }"
                        >
                          <img
                            v-if="!failedIcons[item.ID]"
                            :src="iconUrl(item)"
                            :alt="appName(item)"
                            loading="lazy"
                            @error="markIconFailed(item.ID)"
                            class="atv-app-icon-img shadow-sm"
                          />
                          <span
                            v-else
                            class="atv-app-initial"
                            :aria-label="appName(item)"
                          >{{ (appName(item) || "?").charAt(0).toUpperCase() }}</span>
                          <div
                            class="absolute w-full h-full top-0 flex items-center justify-center bg-[#00000066] atv-app-icon-mask"
                            v-show="isInstalling(item)"
                          >
                            <span
                              class="loading loading-spinner loading-lg text-slate-100"
                            ></span>
                          </div>
                          <span
                            v-if="item.deactivated"
                            class="atv-app-deactivated-badge"
                          >{{ $t("home.table.signing.deactivated_badge") }}</span>
                        </div>
                      </div>
                    </div>

                    <div class="flex flex-col justify-start prose atv-app-text">
                      <div class="atv-app-name">{{ appName(item) }}</div>
                      <div class="stat-title text-sm">{{ item.version }}</div>
                      <!-- The same IPA installed with and without a custom bundle
                           identifier is two different apps on the device: show the
                           identifier so the two rows can be told apart. -->
                      <div
                        v-if="item.custom_identifier"
                        class="stat-title text-xs truncate"
                        :title="item.custom_identifier"
                      >
                        {{ item.custom_identifier }}
                      </div>
                      <div class="stat-title text-sm">
                        <a
                          class="link link-hover stat-title font-normal"
                          :href="logUrl(item)"
                          :title="$t('home.table.tips.view_log')"
                          target="_blank"
                          >{{ formatRefreshDate(item) }}</a
                        >
                      </div>
                      <div class="flex flex-wrap items-center gap-1 atv-source-line">
                        <button
                          type="button"
                          class="badge badge-info badge-sm max-w-full atv-source-badge"
                          v-if="item.source.latest_build_id"
                          :title="$t('home.source.manage')"
                          @click="openSourceDialog(item)"
                        >
                          <span class="truncate">{{
                            $t("home.source.available", { version: item.source.latest_version })
                          }}</span>
                        </button>
                        <button
                          v-else-if="item.source.kind"
                          type="button"
                          class="atv-source-chip max-w-full"
                          :title="item.source.url"
                          @click="openSourceDialog(item)"
                        >
                          <span class="w-3.5 h-3.5 shrink-0">
                            <GithubIcon v-if="item.source.kind === 'github'" />
                            <LinkIcon v-else />
                          </span>
                          <span class="truncate">{{ item.source.version || "—" }}</span>
                          <span class="badge badge-ghost badge-xs shrink-0" v-if="item.source.auto_update">{{
                            $t("home.source.auto")
                          }}</span>
                        </button>
                      </div>
                    </div>
                  </div>
                </td>
                <td class="lg:break-all" v-html="formatDeviceName(item)">
                </td>
                <td class="lg:break-all">
                  <div v-if="isExternalApp(item)" class="flex flex-col items-start gap-y-1">
                    <span class="badge atv-badge-external min-w-max">{{
                      $t("home.table.signing.external_badge")
                    }}</span>
                    <div
                      class="tooltip"
                      :data-tip="externalErrorText(item)"
                      v-if="externalErrorText(item)"
                    >
                      <div class="text-red-500">{{ identityName(item) }}</div>
                    </div>
                    <div v-else>{{ identityName(item) }}</div>
                  </div>
                  <template v-else>
                    <div class="tooltip" :data-tip="$t('home.table.tips.account_invalid')" v-if="item.refreshed_error == 1">
                      <div class="text-red-500">{{ accountName(item) }}</div>
                    </div>
                    <div v-else :title="accountNicknames[item.account] ? item.account : null">
                      {{ accountName(item) }}
                    </div>
                  </template>
                </td>
                <td>
                  <div :class="expiryHue(item) === null ? 'badge badge-ghost min-w-max' : 'badge atv-expiry min-w-max'"
                    :style="{ '--expiry-hue': expiryHue(item) }">
                    {{ formatExpiredTime(item) }}
                  </div>
                  <div
                    v-if="isExternalApp(item) && item.expiration_date"
                    class="stat-title text-xs mt-1 whitespace-nowrap"
                    :title="$t('home.table.tips.reinstall_external')"
                  >
                    {{ $t("home.table.signing.valid_until", { date: formatDate(item.expiration_date) }) }}
                  </div>
                </td>
                <td>
                  <div class="flex gap-x-2 atv-app-actions">
                    <button
                      type="button"
                      class="btn atv-action atv-action--update"
                      v-if="item.source.latest_build_id"
                      :disabled="isInstalling(item)"
                      @click="updateApp(item)"
                    >{{ $t("home.table.button.update") }}</button>
                    <button
                      type="button"
                      class="btn atv-action atv-action--refresh"
                      v-if="!item.source.latest_build_id"
                      :title="isExternalApp(item) ? $t('home.table.tips.reinstall_external') : undefined"
                      @click="refreshApp(item)"
                    >{{
                      isExternalApp(item)
                        ? $t("home.table.button.reinstall")
                        : $t("home.table.button.refresh")
                    }}</button>
                    <RowMenu
                      @close="resetConfirmDelete"
                      @leave="resetConfirmDelete"
                    >
                      <div
                        tabindex="0"
                        role="button"
                        class="btn atv-action"
                      >{{ $t("home.table.button.more") }}</div>
                      <template #menu>
                        <ul
                          tabindex="0"
                          class="dropdown-content menu p-2 shadow bg-base-100 rounded-box w-48 gap-1"
                        >
                          <li>
                            <a @click="openSourceDialog(item)">
                              <span class="w-4 h-4 shrink-0">
                                <GithubIcon v-if="item.source.kind === 'github'" />
                                <LinkIcon v-else />
                              </span>
                              {{
                                item.source.kind
                                  ? $t("home.source.manage")
                                  : $t("home.source.track")
                              }}
                            </a>
                          </li>
                          <li v-if="item.source.latest_build_id">
                            <a
                              :title="isExternalApp(item) ? $t('home.table.tips.reinstall_external') : undefined"
                              @click="refreshApp(item)"
                            >
                              <span class="w-4 h-4 shrink-0">
                                <RefreshIcon />
                              </span>
                              {{
                                isExternalApp(item)
                                  ? $t("home.table.button.reinstall")
                                  : $t("home.table.button.refresh")
                              }}
                            </a>
                          </li>
                          <li v-if="!isExternalApp(item)">
                            <a @click="reinstallApp(item)">
                              <span class="w-4 h-4 shrink-0">
                                <DownloadIcon />
                              </span>
                              {{ $t("home.table.button.reinstall") }}
                            </a>
                          </li>
                          <li v-if="canDeactivate(item)">
                            <a @click="openDeactivateDialog(item)">
                              <span class="w-4 h-4 shrink-0">
                                <PowerOffIcon />
                              </span>
                              {{ $t("home.table.button.deactivate") }}
                            </a>
                          </li>
                          <li v-if="canActivate(item)">
                            <a @click="activateApp(item)">
                              <span class="w-4 h-4 shrink-0">
                                <PowerIcon />
                              </span>
                              {{ $t("home.table.button.activate") }}
                            </a>
                          </li>
                          <li v-if="confirmDeleteId !== item.ID">
                            <a class="atv-menu-danger" @click="confirmDelete(item)">
                              <span class="w-4 h-4 shrink-0">
                                <DismissIcon />
                              </span>
                              {{ $t("home.table.button.delete") }}
                            </a>
                          </li>
                          <li v-else>
                            <a class="atv-menu-danger" @click="deleteApp(item)">
                              <span class="w-4 h-4 shrink-0">
                                <DismissIcon />
                              </span>
                              {{ $t("home.table.button.confirm_delete") }}
                            </a>
                          </li>
                        </ul>
                      </template>
                    </RowMenu>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>

          <div class="empty" v-show="list.length == 0">
            {{ $t("home.table.tips.no_data") }}
          </div>
        </div>

        <div
          class="stat-title text-sm whitespace-normal atv-refresh-footer-note"
        >
          {{ $t("home.table.tips.footer") }}
        </div>
        <div
          v-if="hasExternalApps"
          class="stat-title text-sm whitespace-normal atv-refresh-footer-note"
        >
          {{ $t("home.table.tips.footer_external") }}
        </div>
      </div>
    </div>

    <CertificateRevokeDialog
      ref="certificateRevokeDialog"
      @confirm="confirmCertificateRevoke"
      @close="closeCertificateRevoke"
    />

    <DeactivateAppDialog
      ref="deactivateDialog"
      @confirm="performDeactivate"
      @close="closeDeactivateDialog"
    />

    <SwapConfirmDialog
      ref="swapDialog"
      @confirm="confirmSwapActivate"
      @close="closeSwapDialog"
    />

    <SourceDialog
      ref="sourceDialog"
      @saved="fetchAppList"
      @update-started="onUpdateStarted"
    />
  </div>
</template>


<script>
import dayjs from "dayjs";
import api from "@/api/api";
import { toast } from "vue3-toastify";
import { truncateIP } from "@/utils/utils";
import { homeShell } from "@/utils/home-shell";
import SourceDialog from "@/components/SourceDialog.vue";
import AppSidebar from "@/components/AppSidebar.vue";
import RowMenu from "@/components/RowMenu.vue";
import CertificateRevokeDialog from "@/components/CertificateRevokeDialog.vue";
import DeactivateAppDialog from "@/components/DeactivateAppDialog.vue";
import SwapConfirmDialog from "@/components/SwapConfirmDialog.vue";
import { takePendingCertificateReset } from "@/utils/install-error-feedback.mjs";
import { updateFailed } from "@/utils/source.mjs";

export default {
  name: "Home",
  components: { CertificateRevokeDialog, DeactivateAppDialog, SwapConfirmDialog, SourceDialog, AppSidebar, RowMenu },
  data() {
    return {
      list: [],
      installingApps: [],
      checkInstallingTimer: null,
      newInstallToastId: null,
      sortKey: "",
      sortOrder: "asc",
      failedIcons: {},
      identities: null,
      // Nicknames of the signed-in Apple accounts, by email.
      accountNicknames: {},
      checkingUpdates: false,
      // IDs of apps whose update request is pending. The installing list
      // polled from the server does not include them yet.
      pendingUpdates: {},
      // IDs of apps whose manual refresh is pending. When one finishes at the
      // Apple ID certificate limit, the home page offers the same certificate
      // choice as the install page and retries it with that authorization.
      pendingRefreshIds: {},
      // App currently explained by the certificate dialog, if any.
      certificateRevokeApp: null,
      // What the certificate dialog will retry: "refresh" or "activate".
      certificateRevokeKind: "refresh",
      // ID of the app armed for deletion in the row dropdown menu. Clicking
      // delete once arms it, clicking again confirms.
      confirmDeleteId: null,
      // App whose deactivation the confirmation dialog is about, if any.
      deactivateTarget: null,
      // App whose activation waits for the swap confirmation, if any: the
      // activation needs a free slot that swapping the previewed victim out
      // provides. swapVictim holds that preview while the dialog is open, and
      // swapRevokeSerial the certificate choice made before it, if any.
      swapTarget: null,
      swapVictim: null,
      swapRevokeSerial: "",
      // Whether the installed plumesign can back up, uninstall and restore an
      // app. Both swap buttons are hidden when it cannot.
      appCapabilities: { deactivate: false, activate: false },
      // IDs of apps whose deactivate/activate request is pending. The polled
      // installing list does not include them yet.
      pendingStateIds: {},
      // Shared sidebar store: devices/services/forget state live here so the
      // desktop left column and the global phone drawer stay in sync.
      homeShell,
    };
  },
  computed: {
    hasTrackedApps: function () {
      return this.list.some((item) => item.source.kind);
    },
    sortedList: function () {
      let list = this.list.slice();
      if (this.sortKey) {
        let order = this.sortOrder === "asc" ? 1 : -1;
        list.sort((a, b) => {
          let valA = this.getSortValue(a, this.sortKey);
          let valB = this.getSortValue(b, this.sortKey);
          if (valA < valB) return -1 * order;
          if (valA > valB) return 1 * order;
          return 0;
        });
      }
      return list;
    },
    hasExternalApps: function () {
      return this.list.some((item) => this.isExternalApp(item));
    },
  },
  created() {
    this.fetchData();
  },
  unmounted() {
    this.checkInstallingTimer && clearTimeout(this.checkInstallingTimer);
    if (this.newInstallToastId) {
      toast.update(this.newInstallToastId, {
        type: "success",
        isLoading: false,
        autoClose: 3000,
      });
      this.newInstallToastId = null;
    }
  },
  methods: {
    fetchData() {
      let _this = this;

      // Devices/services live in the shared sidebar store (also used by the
      // global phone drawer); loading here keeps the desktop column populated.
      homeShell.load();

      _this.checkInstallingApp();
      _this.fetchAppList();

      api.getAppCapabilities().then((res) => {
        _this.appCapabilities = res.data || { deactivate: false, activate: false };
      }).catch(() => {
        // Unknown capability: keep the buttons hidden rather than failing on click.
        _this.appCapabilities = { deactivate: false, activate: false };
      });

      api.getAccounts().then((res) => {
        const nicknames = {};
        for (const account of Object.values(res.data || {})) {
          if (account.nickname) nicknames[account.email] = account.nickname;
        }
        _this.accountNicknames = nicknames;
      });

      api.getSigningIdentities().then((res) => {
        _this.identities = res.data || [];
      }).catch(() => {
        // Unknown identities: an app must not be labelled with a deleted identity.
        _this.identities = null;
      });
    },
    fetchAppList() {
      let _this = this;

      return api.getAppList().then((res) => {
        _this.list = res.data;
      });
    },
    checkInstallingApp() {
      let _this = this;

      api
        .getInstallingApps()
        .then((res) => {
          _this.installingApps = res.data || [];

          // An empty list means every queued install finished. Reload the app
          // list, report how the deactivate/activate operations we followed
          // ended, then offer the certificate dialog for a limit stop.
          if (_this.installingApps.length == 0) {
            _this
              .fetchAppList()
              .then(() => {
                _this.settlePendingStates();
                _this.offerPendingCertificateReset();
              })
              .catch(() => {
                // Reloading failed: keep the pending operations for the next
                // poll instead of reporting an outcome from stale data.
              });

            if (_this.newInstallToastId) {
              toast.remove(_this.newInstallToastId);
              _this.newInstallToastId = null;
            }
          }

          // Show persistent toast for new installs triggered via REST API (ID == 0)
          let newInstall = _this.installingApps.find((a) => a.ID == 0);
          if (newInstall) {
            if (!_this.newInstallToastId) {
              _this.newInstallToastId = toast.loading(
                _this.$t("home.toast.installing_app", { name: newInstall.ipa_name }),
                { autoClose: false }
              );
            }
          }

          if (_this.installingApps.length > 0) {
            // Repeat the detection until it is completed.
            _this.checkInstallingAppDelay();
          }
        })
        .catch(() => {
          // A single failed poll must not leave the app stuck on "installing":
          // keep polling until the installing list can be read again.
          _this.checkInstallingAppDelay();
        });
    },
    // settlePendingStates reports how the deactivate/activate operations this
    // page is following ended. Once an app leaves the installing list its
    // operation is done: an app that is not in the expected state failed, and
    // its operation_error explains why. Certificate-limit stops are left to
    // offerPendingCertificateReset so the revocation dialog still opens.
    settlePendingStates() {
      for (const idStr of Object.keys(this.pendingStateIds)) {
        const id = Number(idStr);
        const kind = this.pendingStateIds[id];

        // Still queued or running: wait for a later poll.
        if ((this.installingApps || []).some((app) => app.ID === id)) continue;

        const app = this.list.find((item) => item.ID === id);
        if (!app) {
          delete this.pendingStateIds[id];
          continue;
        }
        // An activation at the certificate limit is handled by the revoke
        // dialog, not reported as a generic failure.
        if (kind === "activate" && Number(app.refreshed_error) === 5) continue;

        const ok =
          kind === "deactivate" ? app.deactivated === true : app.deactivated === false;
        if (!ok) {
          const fallback =
            kind === "deactivate"
              ? this.$t("home.toast.deactivate_failed")
              : this.$t("home.toast.activate_failed");
          toast.error(app.operation_error || fallback);
        }
        delete this.pendingStateIds[id];
      }
    },
    checkInstallingAppDelay() {
      let _this = this;

      if (this.checkInstallingTimer) {
        clearTimeout(this.checkInstallingTimer);
      }

      this.checkInstallingTimer = setTimeout(function () {
        _this.checkInstallingApp();
      }, 10 * 1000);
    },
    confirmDelete(item) {
      this.confirmDeleteId = item.ID;
    },
    resetConfirmDelete() {
      this.confirmDeleteId = null;
    },
    // canDeactivate shows the deactivate item only for an installed Apple ID
    // app of a supported engine that is not already deactivated.
    canDeactivate(item) {
      return (
        this.appCapabilities.deactivate &&
        !this.isExternalApp(item) &&
        !item.deactivated &&
        !this.isInstalling(item)
      );
    },
    // canActivate shows the activate item only for a deactivated Apple ID app
    // of a supported engine.
    canActivate(item) {
      return (
        this.appCapabilities.activate &&
        !this.isExternalApp(item) &&
        item.deactivated &&
        !this.isInstalling(item)
      );
    },
    // openDeactivateDialog asks for confirmation, explaining what deactivating
    // does, before running the deactivation.
    openDeactivateDialog(item) {
      this.deactivateTarget = item;
      this.$refs.deactivateDialog.show(this.appName(item));
    },
    closeDeactivateDialog() {
      this.deactivateTarget = null;
    },
    // performDeactivate runs after the user confirms the dialog. It shares the
    // installing spinner and poll flow with refresh/reinstall.
    performDeactivate() {
      const item = this.deactivateTarget;
      this.deactivateTarget = null;
      if (!item) return;

      this.pendingStateIds[item.ID] = "deactivate";
      this.installingApps.push(item);
      api
        .deactivateApp(item.ID)
        .then(() => {
          this.checkInstallingAppDelay();
          toast.info(
            this.$t("home.toast.deactivate_started", { name: this.appName(item) })
          );
        })
        .catch(() => {
          delete this.pendingStateIds[item.ID];
          this.installingApps = this.installingApps.filter((app) => app.ID !== item.ID);
          this.fetchAppList();
        });
    },
    // activateApp re-installs a deactivated app and restores its data. When
    // the account is at the free 3-app limit it first previews the app that
    // would be swapped out and asks for confirmation. A previous activation
    // may have stopped at the certificate limit: ask which certificate may be
    // revoked before retrying, like refresh does.
    activateApp(item) {
      if (this.isInstalling(item)) return;
      if (!this.isExternalApp(item) && Number(item.refreshed_error) === 5) {
        this.openCertificateRevocation(item, "activate");
        return;
      }
      this.previewSwapThenActivate(item, "");
    },
    // previewSwapThenActivate asks the server whether activating item needs
    // another app swapped out. With a victim it opens the swap confirmation
    // and waits; without one (or if the preview fails) it activates directly
    // and lets the worker resolve any slot state at run time.
    previewSwapThenActivate(item, revokeCertificateSerial) {
      let _this = this;
      api
        .getSwapVictim(item.ID)
        .then((res) => {
          const victim = res.data;
          if (victim && victim.id) {
            _this.swapTarget = item;
            _this.swapVictim = victim;
            _this.swapRevokeSerial = revokeCertificateSerial || "";
            _this.$refs.swapDialog.show(_this.appName(item), victim.ipa_name);
            return;
          }
          _this.startActivate(item, revokeCertificateSerial, 0);
        })
        .catch(() => {
          _this.startActivate(item, revokeCertificateSerial, 0);
        });
    },
    confirmSwapActivate() {
      const item = this.swapTarget;
      const victim = this.swapVictim;
      const serial = this.swapRevokeSerial || "";
      this.swapTarget = null;
      this.swapVictim = null;
      this.swapRevokeSerial = "";
      if (!item) return;
      this.startActivate(item, serial, victim ? victim.id : 0);
    },
    closeSwapDialog() {
      this.swapTarget = null;
      this.swapVictim = null;
      this.swapRevokeSerial = "";
    },
    startActivate(item, revokeCertificateSerial, swapVictimID) {
      let _this = this;

      _this.pendingStateIds[item.ID] = "activate";
      _this.installingApps.push(item);

      const data = {};
      if (revokeCertificateSerial) {
        data.revoke_certificate_serial = revokeCertificateSerial;
      }
      if (swapVictimID) {
        data.swap_victim_id = swapVictimID;
      }
      api
        .activateApp(item.ID, Object.keys(data).length ? data : undefined)
        .then(() => {
          _this.checkInstallingAppDelay();
          toast.info(
            _this.$t("home.toast.activate_started", { name: _this.appName(item) })
          );
        })
        .catch(() => {
          delete _this.pendingStateIds[item.ID];
          _this.installingApps = _this.installingApps.filter((app) => app.ID !== item.ID);
          _this.fetchAppList();
        });
    },
    deleteApp(item, closePopper) {
      let _this = this;

      _this.confirmDeleteId = null;
      api.deleteApp(item.ID).then((res) => {
        _this.fetchData();
      });

      closePopper?.();
    },
    refreshApp(item) {
      if (this.isInstalling(item)) return;
      // A previous refresh already failed at the certificate limit: ask which
      // certificate may be revoked before retrying, like the install page does.
      if (!this.isExternalApp(item) && Number(item.refreshed_error) === 5) {
        this.openCertificateRevocation(item);
        return;
      }
      this.startRefresh(item, "");
    },
    startRefresh(item, revokeCertificateSerial) {
      let _this = this;

      _this.pendingRefreshIds[item.ID] = true;
      _this.installingApps.push(item);

      const data = revokeCertificateSerial
        ? { revoke_certificate_serial: revokeCertificateSerial }
        : undefined;
      api
        .refreshApp(item.ID, data)
        .then((res) => {
          _this.checkInstallingAppDelay();
          if (_this.isExternalApp(item)) {
            toast.info(
              this.$t("home.toast.reinstall_app_started", {
                name: item.ipa_name,
              })
            );
            return;
          }
          toast.info(
            this.$t("home.toast.refresh_app_started", {
              name: item.ipa_name,
            })
          );
        })
        .catch(() => {
          // The request never started; stop showing it as installing and
          // forget the result this page was waiting for.
          delete _this.pendingRefreshIds[item.ID];
          _this.installingApps = _this.installingApps.filter((app) => app.ID !== item.ID);
          _this.fetchAppList();
        });
    },
    // openCertificateRevocation asks which certificate may be revoked for
    // item. The dialog only collects the choice; kind records whether the
    // retry is a refresh or an activation so the confirmed serial is sent to
    // the right request.
    openCertificateRevocation(item, kind) {
      if (!item || !item.account || this.certificateRevokeApp) return;
      this.certificateRevokeApp = item;
      this.certificateRevokeKind = kind === "activate" ? "activate" : "refresh";
      this.$refs.certificateRevokeDialog.show(item.account);
    },
    confirmCertificateRevoke(serial) {
      const item = this.certificateRevokeApp;
      const kind = this.certificateRevokeKind;
      this.certificateRevokeApp = null;
      this.certificateRevokeKind = "refresh";
      if (!item || !serial) return;
      if (kind === "activate") {
        this.previewSwapThenActivate(item, serial);
      } else {
        this.startRefresh(item, serial);
      }
      this.offerPendingCertificateReset();
    },
    closeCertificateRevoke() {
      this.certificateRevokeApp = null;
      this.certificateRevokeKind = "refresh";
      this.offerPendingCertificateReset();
    },
    // offerPendingCertificateReset opens the certificate dialog for a refresh
    // or activation that finished at the account limit. It runs after the app
    // list is reloaded, once the queued task has recorded its result.
    offerPendingCertificateReset() {
      if (this.certificateRevokeApp) return;
      let item = takePendingCertificateReset(this.list, this.pendingRefreshIds);
      if (item) {
        this.openCertificateRevocation(item, "refresh");
        return;
      }
      item = takePendingCertificateReset(this.list, this.pendingStateIds);
      if (item) this.openCertificateRevocation(item, "activate");
    },
    reinstallApp(item) {
      let _this = this;

      _this.installingApps.push(item);

      api.reinstallApp(item.ID).then((res) => {
        _this.checkInstallingAppDelay();
        toast.info(
          this.$t("home.toast.reinstall_app_started", {
            name: item.ipa_name,
          })
        );
      });
    },
    isExternalApp(item) {
      return item.signing_mode === "external_certificate";
    },
    // accountName names the Apple ID of an app by its nickname, or its email.
    accountName(item) {
      return this.accountNicknames[item.account] || item.account;
    },
    identityName(item) {
      if (!this.identities) {
        // Neutral placeholder while the identities are loading or unavailable.
        return "—";
      }
      const identity = this.identities.find((entry) => entry.id === item.signing_identity_id);
      return identity ? identity.name : this.$t("home.table.signing.identity_missing");
    },
    // externalErrorText explains the last failure of an external-certificate app.
    externalErrorText(item) {
      switch (item.refreshed_error) {
        case 2:
          return this.$t("home.table.tips.signing_identity_error");
        case 3:
          return this.$t("home.table.tips.signing_error");
        case 4:
          return this.$t("home.table.tips.transport_error");
        default:
          return "";
      }
    },
    formatDate(value) {
      return dayjs(value).format("YYYY-MM-DD");
    },
    updateApp(item) {
      // The request fetches the source before it queues the update: the app
      // shows as installing meanwhile, so another click cannot queue it twice.
      this.pendingUpdates[item.ID] = true;
      api
        .updateAppFromSource(item.ID, {})
        .then((res) => {
          this.onUpdateStarted(item, res.data);
        })
        .catch((err) => {
          // request.js already shows the error.
          console.error(err);
        })
        .finally(() => {
          delete this.pendingUpdates[item.ID];
        });
    },
    onUpdateStarted(item, data) {
      this.installingApps.push(item);
      this.checkInstallingAppDelay();
      toast.info(
        this.$t("home.toast.update_started", {
          name: this.appName(item),
          version: data.version,
        })
      );
    },
    openSourceDialog(item) {
      this.$refs.sourceDialog.show(item);
    },
    // sourceWarning explains why an app needs attention: the last check
    // failed, or its latest build failed to install and is not retried.
    sourceWarning(item) {
      const source = item.source;
      if (source.check_error) return source.check_error;
      return updateFailed(source) ? this.$t("home.source.update_failed", { version: source.latest_version }) : "";
    },
    // refreshErrorTip maps the refreshed_error code to its message.
    refreshErrorTip(item) {
      if (this.isExternalApp(item)) return this.externalErrorText(item);
      if (item.refreshed_error == 1) {
        return this.$t("home.table.tips.account_invalid");
      }
      if (item.refreshed_error == 5) {
        return this.$t("home.table.tips.certificate_limit");
      }
      if (!item.refreshed_result && item.refreshed_date) {
        return this.$t("home.table.tips.refresh_failed");
      }
      return "";
    },
    // indicatorTip explains the corner badge: the refresh failure reason
    // first, then any source warning.
    indicatorTip(item) {
      const tips = [];
      const refreshTip = this.refreshErrorTip(item);
      if (refreshTip) tips.push(refreshTip);
      const warning = this.sourceWarning(item);
      if (warning) tips.push(warning);
      return tips.join("\n");
    },
    checkUpdates() {
      this.checkingUpdates = true;
      api
        .checkSourceUpdates()
        .then((res) => {
          this.list = res.data || [];
          const tracked = this.list.filter((item) => item.source.kind);
          const updates = tracked.filter((item) => item.source.latest_build_id).length;
          const errors = tracked.filter((item) => item.source.check_error).length;
          if (updates > 0) {
            toast.info(this.$t("home.toast.updates_available", { count: updates }));
          } else if (errors > 0) {
            toast.warning(this.$t("home.toast.check_errors", { count: errors }));
          } else {
            toast.success(this.$t("home.toast.check_done"));
          }
        })
        .catch((err) => {
          // request.js already shows the error.
          console.error(err);
        })
        .finally(() => {
          this.checkingUpdates = false;
        });
    },
    installIpa(device) {
      this.$router.push({ name: "install", params: { id: device.id } });
    },
    appName(item) {
      return item.custom_name || item.ipa_name;
    },
    expiryHue(item) {
      const date = item.expiration_date || item.refreshed_date || item.installed_date;
      if (!date) return null;
      const expires = item.expiration_date ? dayjs(date) : dayjs(date).add(7, "day");
      if (!expires.isValid()) return null;

      const remainingMs = expires.diff(dayjs());
      const sevenDaysMs = 7 * 24 * 60 * 60 * 1000;
      const fraction = Math.max(0, Math.min(1, remainingMs / sevenDaysMs));
      return Math.round(fraction * 120);
    },
    formatExpiredTime(item) {
      let time = item.refreshed_date || item.installed_date;
      if (!time && !item.expiration_date) return "-";

      let expired_date = time ? dayjs(time).add(7, "day") : null;
      if (item.expiration_date) {
        expired_date = dayjs(item.expiration_date);
      }

      // If it has already expired
      if (expired_date.diff(dayjs()) <= 0) {
        return this.$t("home.table.expired_time_format.expired_tips");
      }

      // Display by day priority, show days for durations of 1 day or more
      let days = expired_date.diff(dayjs(), "day");
      if (days >= 1) {
        return this.$t("home.table.expired_time_format.days", {
          num: days,
          count: days,
        });
      }

      // Display hours when less than 1 day
      let hours = expired_date.diff(dayjs(), "hour");
      if (hours >= 1) {
        return this.$t("home.table.expired_time_format.hours", {
          num: hours,
          count: hours,
        });
      }

      // Less than 1 hour
      return this.$t("home.table.expired_time_format.less_than_hour");
    },
    forgetDevice(item) {
      // Arm/confirm through the shared store (which also refreshes the list).
      homeShell.forgetDevice(item);
    },
    isIOSApp(item) {
      if (!item || !item.device_class) return false;
      const deviceClass = item.device_class.toLowerCase();
      return deviceClass === "iphone" || deviceClass === "ipad";
    },
    // refreshActivityKey picks the label shown under the app name while an
    // operation runs. Deactivating and activating are not installs, so they
    // get their own wording instead of "Installing...".
    refreshActivityKey(item) {
      const kind = this.pendingStateIds[item.ID];
      if (kind === "deactivate") {
        return "home.table.refresh_date_format.deactivating_tips";
      }
      if (kind === "activate") {
        return "home.table.refresh_date_format.activating_tips";
      }
      // A deactivated app that is installing can only be activating, even when
      // this page did not start the request (for example after a reload).
      if (item.deactivated) {
        return "home.table.refresh_date_format.activating_tips";
      }
      return "home.table.refresh_date_format.installing_tips";
    },
    formatRefreshDate(item) {
      let _this = this;
      if (_this.isInstalling(item)) {
        return _this.$t(_this.refreshActivityKey(item));
      }

      if (!item.refreshed_date) return "-";

      let seconds = dayjs().diff(dayjs(item.refreshed_date), "second");
      if (seconds < 60) {
        return _this.$t("home.table.refresh_date_format.seconds", {
          num: seconds,
          count: seconds,
        });
      }
      let miniutes = parseInt(seconds / 60, 10);
      if (miniutes < 60) {
        return _this.$t("home.table.refresh_date_format.miniutes", {
          num: miniutes,
          count: miniutes,
        });
      }
      let hours = parseInt(seconds / 3600, 10);
      if (hours < 24) {
        return _this.$t("home.table.refresh_date_format.hours", {
          num: hours,
          count: hours,
        });
      }
      let days = parseInt(seconds / 24 / 3600, 10);
      return _this.$t("home.table.refresh_date_format.days", {
        num: days,
        count: days,
      });
    },
    formatRefreshResult(item) {
      if (!item.refreshed_date) return "";

      return item.refreshed_result
        ? this.$t("result.success")
        : this.$t("result.fail");
    },
    getSortValue(item, key) {
      if (key === "device") {
        for (let i = 0; i < this.homeShell.devices.length; i++) {
          const dev = this.homeShell.devices[i];
          if (dev.udid == item.udid && dev.status == "paired") {
            return dev.name;
          }
        }
        return "";
      } else if (key === "account") {
        return this.accountName(item) || "";
      } else if (key === "expired_date") {
        // Compute expiration timestamp for sorting.
        // Prefer explicit expiration_date; otherwise use refreshed_date/installed_date + 7 days.
        let time = item.refreshed_date || item.installed_date;
        if (item.expiration_date) {
          return dayjs(item.expiration_date).valueOf();
        }
        if (time) {
          return dayjs(time).add(7, "day").valueOf();
        }
        return 0;
      }
      return "";
    },
    toggleSort(key) {
      if (this.sortKey === key) {
        this.sortOrder = this.sortOrder === "asc" ? "desc" : "asc";
      } else {
        this.sortKey = key;
        this.sortOrder = "asc";
      }
    },
    formatDeviceName(item) {
      let _this = this;
      for (let i = 0; i < _this.homeShell.devices.length; i++) {
        const dev = _this.homeShell.devices[i];
        if (dev.udid == item.udid && dev.status == "paired") {
          return `${dev.name}<br/>(${truncateIP(dev.ip)})`;
        }
      }
      return this.$t("home.sidebar.device_status.unpaired");
    },
    isInstalling(item) {
      if (this.pendingUpdates[item.ID]) return true;
      if (!this.installingApps || this.installingApps.length == 0) return false;

      for (let i = 0; i < this.installingApps.length; i++) {
        if( this.installingApps[i].ID == item.ID) {
          return true;
        }
      }
      return false;
    },
    markIconFailed(id) {
      this.failedIcons[id] = true;
    },
    iconUrl(app) {
      if (app.icon) {
        return `/apps/${app.ID}/icon`;
      } else {
        return "/img/dummy.jpg";
      }
    },
    logUrl(item) {
      return `/apps/${item.ID}/log`;
    },
  },
};
</script>

<script setup>
import DismissIcon from "@/assets/icons/dismiss.svg";
import GithubIcon from "@/assets/icons/github.svg";
import LinkIcon from "@/assets/icons/link.svg";
import RefreshIcon from "@/assets/icons/refresh.svg";
import DownloadIcon from "@/assets/icons/download.svg";
import PowerIcon from "@/assets/icons/power.svg";
import PowerOffIcon from "@/assets/icons/power-off.svg";
</script>


<style lang="postcss" scoped>
/* On phones the device column lives in the global drawer, so the page shows
   only the installed-apps table (consistent with every other page). Tablet and
   desktop keep the original two-column layout. */
@media (max-width: 767px) {
  .home-device-col {
    display: none;
  }
}

.empty {
  background-image: repeating-linear-gradient(
    45deg,
    hsl(var(--b1)),
    hsl(var(--b1)) 13px,
    hsl(var(--b2)) 13px,
    hsl(var(--b2)) 14px
  );
  @apply border-base-300 bg-base-100 rounded-b-box flex min-h-[6rem]  flex-wrap items-center justify-center gap-2 overflow-x-hidden border bg-cover bg-top p-4;
}

/* A deactivated app keeps its icon and data on the device but cannot open
   because its provisioning profile was removed. Grey out the icon and the name
   and overlay a small "Deactivated" badge on the icon. */
.atv-app-deactivated .atv-app-icon-img,
.atv-app-deactivated .atv-app-initial {
  filter: grayscale(1);
  opacity: 0.45;
}

.atv-app-deactivated .atv-app-name {
  opacity: 0.5;
}

.atv-app-deactivated-badge {
  position: absolute;
  inset-inline: 0;
  bottom: 0;
  padding: 1px 0;
  text-align: center;
  font-size: 10px;
  line-height: 1.4;
  font-weight: 600;
  color: #fff;
  background: rgba(0, 0, 0, 0.6);
  border-bottom-left-radius: inherit;
  border-bottom-right-radius: inherit;
  pointer-events: none;
}

/* Danger menu item: keep the original danger red in normal, hover and
   focus states. Beats daisyUI's menu hover rule that resets the color. */
.menu li > .atv-menu-danger {
  color: var(--atv-danger);
}

.menu li > .atv-menu-danger:hover,
.menu li > .atv-menu-danger:focus-visible {
  color: var(--atv-danger-hover);
  background-color: var(--atv-danger-soft);
}

.atv-source-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-height: 22px;
  padding: 1px 8px;
  border: 1px solid var(--atv-border);
  border-radius: 999px;
  background: var(--atv-surface-alt);
  color: var(--atv-muted);
  font-size: 0.75rem;
  font-weight: 650;
  white-space: nowrap;
  transition: border-color 150ms ease, color 150ms ease;
}

.atv-source-chip:hover,
.atv-source-chip:focus-visible {
  border-color: var(--atv-accent);
  color: var(--atv-accent);
}

/* Keep the tooltip bubble anchored to the corner badge: daisyUI's
   .tooltip sets position relative, which would override the
   .indicator-item absolute corner positioning, so pin it back. */
.atv-indicator-tip {
  position: absolute;
}

/* Undo the white-space: nowrap inherited from .indicator-item so the
   tooltip bubble wraps long error messages instead of one long line,
   while pre-line keeps the line break between combined messages. */
.atv-indicator-tip::before {
  white-space: pre-line;
  text-align: left;
  /* Source errors carry unbreakable URLs: break them so the text stays
     inside the bubble instead of running over it and the table behind. */
  overflow-wrap: anywhere;
}

.atv-source-line .badge-info {
  white-space: nowrap;
  color: var(--atv-success-text);
  background: var(--atv-success-soft);
  border-color: var(--atv-success-border);
}

/* The "X available" badge opens the source dialog, so it should read as a
   clickable control rather than a static label. */
.atv-source-line .atv-source-badge {
  cursor: pointer;
  transition: background-color 150ms ease, border-color 150ms ease;
}

.atv-source-line .atv-source-badge:hover,
.atv-source-line .atv-source-badge:focus-visible {
  background: var(--atv-surface-hover);
  border-color: var(--atv-success-text);
}

:deep(.popper) {
  background: var(--atv-surface);
  padding: 12px;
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
</style>
