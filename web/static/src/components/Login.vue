<template>
  <div>
       <!-- Login Modal -->
    <dialog
      ref="loginModal"
      :class="['modal', { 'modal-open': loginDialogVisible }]"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg">{{ $t("install.login_modal.title") }}</h3>
        <form ref="loginForm" class="flex flex-col gap-y-4 mt-4" @submit.prevent>
          <div class="form-control w-full">
            <label class="label">
              <span class="label-text">{{
                $t("install.form.account.label")
              }}</span>
            </label>
            <input
              type="text"
              class="input input-bordered w-full"
              placeholder="xxxx@example.com"
              v-model="loginForm.account"
              required
            />
          </div>
          <div class="form-control w-full">
            <label class="label">
              <span class="label-text">{{
                $t("install.form.password.label")
              }}</span>
            </label>
            <input
              type="password"
              class="input input-bordered w-full"
              v-model="loginForm.password"
              required
            />
          </div>
        </form>
        <div class="modal-action">
          <a
            v-if="loginFailed"
            class="link link-hover mr-auto self-center"
            :href="loginHelpUrl"
            target="_blank"
            rel="noopener noreferrer"
          >{{ $t("install.login_modal.error.help") }}</a>
          <button class="btn" @click="loginDialogVisible = false">
            {{ $t("install.login_modal.button.close") }}
          </button>
          <button
            class="btn btn-primary"
            @click="onLoginSubmit"
            :disabled="loginLoading"
          >
            <span class="loading loading-spinner" v-show="loginLoading"></span>
            {{ $t("install.login_modal.button.login") }}
          </button>
        </div>
      </div>
    </dialog>

    <!-- Delete Anisette Modal -->
    <dialog
      ref="deleteAnisetteModal"
      :class="['modal', { 'modal-open': deleteAnisetteDialogVisible }]"
      @cancel.prevent="cancelAnisetteDelete"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg">
          {{ $t("install.login_modal.delete_anisette.title") }}
        </h3>
        <p class="py-4 whitespace-pre-line">
          {{ $t("install.login_modal.delete_anisette.message") }}
        </p>
        <div class="flex flex-wrap justify-end gap-2">
          <button
            type="button"
            class="btn"
            @click="cancelAnisetteDelete"
            :disabled="deleteAnisetteLoading"
          >
            {{ $t("install.login_modal.delete_anisette.cancel") }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            @click="confirmAnisetteDelete"
            :disabled="deleteAnisetteLoading"
          >
            <span class="loading loading-spinner" v-show="deleteAnisetteLoading"></span>
            {{ $t("install.login_modal.delete_anisette.confirm") }}
          </button>
        </div>
      </div>
    </dialog>

    <!-- Auth Modal (2FA) -->
    <dialog
      ref="authModal"
      :class="['modal', { 'modal-open': authDialogVisible }]"
    >
      <div class="modal-box">
        <h3 class="font-bold text-lg">
          {{ $t("install.dialog.input_pin.title") }}
        </h3>
        <form ref="authForm" @submit.prevent>
          <p class="py-4">
            <input
              type="text"
              class="input input-bordered input-primary w-full"
              :placeholder="$t('install.dialog.input_pin.input.placeholder')"
              v-model="authForm.authcode"
              required
            />
          </p>
        </form>
        <div class="modal-action">
          <a
            v-if="loginFailed"
            class="link link-hover mr-auto self-center"
            :href="loginHelpUrl"
            target="_blank"
            rel="noopener noreferrer"
          >{{ $t("install.login_modal.error.help") }}</a>
          <button v-if="smsAvailable" class="btn" @click="requestSMSCode" :disabled="authLoading || loginFailed">
            {{ $t("install.dialog.input_pin.button.sms") }}
          </button>
          <button class="btn" @click="authDialogVisible = false">
            {{ $t("install.login_modal.button.close") }}
          </button>
          <button
            class="btn btn-primary"
            @click="onSubmit2FA"
            :disabled="authLoading || loginFailed"
          >
            <span class="loading loading-spinner" v-show="authLoading"></span>
            {{ $t("install.dialog.input_pin.button.submit") }}
          </button>
        </div>
      </div>
    </dialog>
  </div>
</template>

<script>
import api from "@/api/api";
import { toast } from "vue3-toastify";
import { wsUrl } from "@/utils/app-url.mjs";

const LOGIN_HELP_URL =
    "https://github.com/bitxeno/atvloadly/wiki/How-to-resolve-the-login-error";

export default {
    name: "Login",
    data() {
        return {
            loginWebsock: null,
            loginDialogVisible: false,
            loginLoading: false,
            loginErr: "",
            loginFailed: false,
            loginRequiresAnisetteDeletion: false,
            loginAttemptAccount: "",
            loginHelpUrl: LOGIN_HELP_URL,
            authDialogVisible: false,
            authLoading: false,
            smsAvailable: false,
            deleteAnisetteDialogVisible: false,
            deleteAnisetteLoading: false,
            loginForm: {
                account: "",
                password: "",
            },
            authForm: {
                authcode: "",
            },
        };
    },
    methods: {
        // show opens the login dialog. account prefills the Apple ID when an
        // existing account has to log in again.
        show(account = "") {
            this.closeLoginWebSocket();
            this.loginDialogVisible = true;
            this.loginForm.account = account;
            this.loginForm.password = "";
            this.authForm.authcode = "";
            this.loginErr = "";
            this.loginFailed = false;
            this.loginLoading = false;
            this.authLoading = false;
            this.authDialogVisible = false;
            this.smsAvailable = false;
            this.loginRequiresAnisetteDeletion = false;
            this.loginAttemptAccount = "";
            this.deleteAnisetteDialogVisible = false;
            this.deleteAnisetteLoading = false;
        },
        validateForm(formRef) {
            const form = this.$refs[formRef];
            if (!form) return false;
            if (!form.checkValidity()) {
                form.reportValidity();
                return false;
            }
            return true;
        },
        onLoginSubmit() {
            if (!this.validateForm("loginForm")) {
                return;
            }
            this.loginAttemptAccount = this.loginForm.account;
            this.startLogin();
        },
        startLogin() {
            this.closeLoginWebSocket();
            this.loginLoading = true;
            this.loginErr = "";
            this.loginFailed = false;
            this.loginRequiresAnisetteDeletion = false;
            this.authLoading = false;
            this.smsAvailable = false;
            this.initLoginWebSocket();
        },
        closeLoginWebSocket() {
            const socket = this.loginWebsock;
            this.loginWebsock = null;
            if (!socket) return;
            socket.onopen = null;
            socket.onerror = null;
            socket.onmessage = null;
            socket.onclose = null;
            if (typeof socket.close === "function") {
                socket.close();
            }
        },
        initLoginWebSocket() {
            const wsuri = wsUrl("ws/login");
            this.loginWebsock = new WebSocket(wsuri);
            this.loginWebsock.onopen = this.loginWebsocketonopen;
            this.loginWebsock.onerror = this.loginWebsocketonerror;
            this.loginWebsock.onmessage = this.loginWebsocketonmessage;
            this.loginWebsock.onclose = this.loginWebsocketclose;
        },
        loginWebsocketonopen() {
            console.log("Login WebSocket connect success.");
            this.loginWebsocketsend(1, {
                account: this.loginForm.account,
                password: this.loginForm.password,
            });
        },
        loginWebsocketonmessage(e) {
            let _this = this;
            let line = e.data;
            const deleteError = _this.isAnisetteDeleteError(line);
            if (deleteError) {
                _this.loginRequiresAnisetteDeletion = true;
            }

            // plumesign prompts for a code on every 2FA channel (device push and
            // SMS fallback). Match any of them rather than a single fixed
            // string, so a wording change upstream cannot leave the user
            // waiting on a prompt with no dialog to answer it.
            if (_this.is2FAPrompt(line)) {
                _this.authLoading = false;
                _this.authForm.authcode = "";
                _this.smsAvailable = line.toLowerCase().indexOf("type 'sms'") !== -1;
                _this.authDialogVisible = true;
                return;
            }

            if (line.indexOf("Successfully logged in") !== -1 || line.indexOf("Login Succeeded") !== -1) {
                _this.loginLoading = false;
                _this.authLoading = false;
                toast.success(_this.$t("install.toast.login_success"));
                _this.loginDialogVisible = false;
                _this.authDialogVisible = false;
                _this.deleteAnisetteDialogVisible = false;
                _this.deleteAnisetteLoading = false;
                _this.loginRequiresAnisetteDeletion = false;
                _this.loginAttemptAccount = "";
                _this.$emit("success");
                _this.closeLoginWebSocket();
                return;
            }

            if (line.indexOf("Login Failed") !== -1) {
                _this.loginLoading = false;
                _this.authLoading = false;
                _this.loginFailed = true;
                const needsDelete = _this.loginRequiresAnisetteDeletion || _this.isAnisetteDeleteError(_this.loginErr);
                _this.loginRequiresAnisetteDeletion = needsDelete;
                _this.closeLoginWebSocket();
                if (needsDelete && _this.loginAttemptAccount) {
                    _this.deleteAnisetteDialogVisible = true;
                } else {
                    toast.error(_this.loginErr, { autoClose: 7000 });
                }
                return;
            }

            if (deleteError || line.toLowerCase().indexOf("error") !== -1 || _this.loginErr !== "") {
                _this.loginErr += line;
                return;
            }
        },
        loginWebsocketsend(t, data) {
            let _this = this;
            if (typeof data !== "string") {
                data = JSON.stringify(data);
            }
            const json = JSON.stringify({ t: t, d: data });
            _this.loginWebsock.send(json);
        },
        loginWebsocketclose(e) {
            console.log(`login connection closed (${e.code})`);
            this.loginLoading = false;
            this.authLoading = false;
        },
        loginWebsocketonerror(e) {
            console.log("Login WebSocket connect failed.");
            this.loginLoading = false;
            this.authLoading = false;
            this.loginFailed = true;
            toast.error("WebSocket connection failed", { autoClose: 7000 });
        },
        is2FAPrompt(line) {
            if (typeof line !== "string") return false;
            const text = line.toLowerCase();
            return (
                text.indexOf("enter 2fa code") !== -1 ||
                text.indexOf("enter the code sent") !== -1
            );
        },
        // -29004 is Apple's SRP environment mismatch. It is commonly fixed by
        // deleting the account's cached Anisette data before trying again.
        isAnisetteDeleteError(line) {
            if (typeof line !== "string") return false;
            return /(^|[^0-9])-29004(?![0-9])/.test(line);
        },
        cancelAnisetteDelete() {
            if (this.deleteAnisetteLoading) return;
            this.deleteAnisetteDialogVisible = false;
            this.loginRequiresAnisetteDeletion = false;
            this.loginAttemptAccount = "";
        },
        confirmAnisetteDelete() {
            if (this.deleteAnisetteLoading) {
                return Promise.resolve(false);
            }
            const account = this.loginAttemptAccount;
            if (!account) {
                this.cancelAnisetteDelete();
                return Promise.resolve(false);
            }

            this.deleteAnisetteLoading = true;
            return api.removeAnisette({ email: account })
                .then((res) => {
                    if (!res || !res.data) {
                        toast.error(this.$t("install.login_modal.delete_anisette.failed"));
                        return false;
                    }
                    this.deleteAnisetteDialogVisible = false;
                    this.loginRequiresAnisetteDeletion = false;
                    this.loginForm.account = account;
                    this.startLogin();
                    return true;
                })
                .catch((err) => {
                    // request.js already shows the error.
                    console.error(err);
                    return false;
                })
                .finally(() => {
                    this.deleteAnisetteLoading = false;
                });
        },
        onSubmit2FA() {
            let _this = this;
            if (!_this.validateForm("authForm")) {
                return;
            }
            _this.authLoading = true;
            _this.loginWebsocketsend(2, _this.authForm.authcode);
        },
        // plumesign answers with a new prompt for the code from the text message.
        requestSMSCode() {
            this.authLoading = true;
            this.loginWebsocketsend(2, "sms");
        },
    }
}
</script>
