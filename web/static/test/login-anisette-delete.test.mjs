import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const source = readFileSync(new URL("../src/components/Login.vue", import.meta.url), "utf8");
const SRP_ENVIRONMENT_MISMATCH =
  "Authentication SRP error -29004: This action could not be completed due to possible environment mismatch.\n";

function loadHarness(removeAnisette) {
  const script = source
    .match(/<script>([\s\S]*?)<\/script>/)[1]
    .replace(/^import .*;$/gm, "")
    .replace("export default", "globalThis.component =");
  const calls = { remove: [], reset: [], toastErrors: [], toastSuccesses: [] };
  const sockets = [];
  const emitted = [];

  class FakeWebSocket {
    constructor(url) {
      this.url = url;
      this.sent = [];
      this.closed = false;
      sockets.push(this);
    }

    send(message) {
      this.sent.push(JSON.parse(message));
    }

    close() {
      this.closed = true;
    }
  }

  const api = {
    resetAnisette: (payload) => {
      calls.reset.push({ ...payload });
      return Promise.resolve({ data: true });
    },
    removeAnisette: (payload) => {
      calls.remove.push({ ...payload });
      return removeAnisette ? removeAnisette(payload) : Promise.resolve({ data: true });
    },
  };
  const context = vm.createContext({
    api,
    WebSocket: FakeWebSocket,
    wsUrl: (path) => `ws://test/${path}`,
    toast: {
      error: (...args) => calls.toastErrors.push(args),
      success: (...args) => calls.toastSuccesses.push(args),
    },
    console: { log: () => {}, error: () => {} },
  });
  vm.runInContext(script, context);

  const login = {
    ...context.component.data(),
    $t: (key, params) => (params ? `${key}:${params.account}` : key),
    $refs: {
      loginForm: { checkValidity: () => true, reportValidity: () => {} },
    },
    $emit: (...args) => emitted.push([...args]),
  };
  // Vue binds Options API methods to the component instance; mirror that here
  // because WebSocket event handlers are called with the socket as receiver.
  for (const [name, method] of Object.entries(context.component.methods)) {
    login[name] = method.bind(login);
  }
  return { login, calls, sockets, emitted };
}

function startLogin(login, sockets, account = "user@example.com", password = "s3cret!") {
  login.show(account);
  login.loginForm.password = password;
  login.onLoginSubmit();
  const socket = sockets.at(-1);
  socket.onopen();
  return socket;
}

function failLogin(socket, errorLine) {
  socket.onmessage({ data: errorLine });
  socket.onmessage({ data: "ERROR: exit status 1\n" });
  socket.onmessage({ data: "Login Failed!" });
}

test("a -29004 failure asks before deleting the account data and retrying the same credentials", async () => {
  const { login, calls, sockets, emitted } = loadHarness();
  const socket = startLogin(login, sockets);
  const firstRequest = JSON.parse(socket.sent[0].d);
  assert.deepEqual(firstRequest, { account: "user@example.com", password: "s3cret!" });

  socket.onmessage({ data: SRP_ENVIRONMENT_MISMATCH });
  assert.equal(login.loginRequiresAnisetteDeletion, true);
  assert.equal(login.deleteAnisetteDialogVisible, false, "wait until the failed attempt has ended");

  socket.onmessage({ data: "Login Failed!" });
  assert.equal(login.deleteAnisetteDialogVisible, true);
  assert.equal(login.loginFailed, true);
  assert.equal(login.loginLoading, false);
  assert.equal(login.loginAttemptAccount, "user@example.com");
  assert.equal(login.loginWebsock, null);
  assert.equal(socket.closed, true, "the failed socket is closed before the prompt");
  assert.equal(socket.onmessage, null, "late events from the failed socket are ignored");
  assert.deepEqual(calls.remove, [], "nothing is deleted before the user confirms");
  assert.equal(sockets.length, 1, "nothing is retried before the user confirms");
  assert.deepEqual(calls.toastErrors, [], "the confirmation replaces the generic error toast");

  const confirmation = login.confirmAnisetteDelete();
  assert.equal(login.deleteAnisetteLoading, true);
  assert.equal(await confirmation, true);

  assert.deepEqual(calls.remove, [{ email: "user@example.com" }]);
  assert.deepEqual(calls.reset, [], "the -29004 flow deletes data and never resets it");
  assert.equal(login.deleteAnisetteDialogVisible, false);
  assert.equal(login.deleteAnisetteLoading, false);
  assert.equal(login.loginLoading, true);
  assert.equal(sockets.length, 2);

  const retry = sockets.at(-1);
  assert.notEqual(retry, socket);
  assert.equal(retry.url, "ws://test/ws/login");
  retry.onopen();
  assert.deepEqual(JSON.parse(retry.sent[0].d), {
    account: "user@example.com",
    password: "s3cret!",
  });

  retry.onmessage({ data: "Login Succeeded!" });
  assert.equal(login.loginDialogVisible, false);
  assert.equal(login.loginAttemptAccount, "");
  assert.equal(login.loginRequiresAnisetteDeletion, false);
  assert.equal(retry.closed, true);
  assert.deepEqual(emitted, [["success"]]);
});

test("confirmation deletes the account data that failed even if the form changed meanwhile", async () => {
  const { login, calls, sockets } = loadHarness();
  const socket = startLogin(login, sockets, "failed@example.com", "original-secret");
  failLogin(socket, SRP_ENVIRONMENT_MISMATCH);

  login.loginForm.account = "someone-else@example.com";
  await login.confirmAnisetteDelete();

  assert.deepEqual(calls.remove, [{ email: "failed@example.com" }]);
  assert.deepEqual(calls.reset, []);
  const retry = sockets.at(-1);
  retry.onopen();
  assert.deepEqual(JSON.parse(retry.sent[0].d), {
    account: "failed@example.com",
    password: "original-secret",
  });
});

test("ordinary login failures do not offer to delete Anisette data", () => {
  const { login, calls, sockets } = loadHarness();
  const socket = startLogin(login, sockets);

  socket.onmessage({ data: "ERROR: incorrect password\n" });
  socket.onmessage({ data: "Login Failed!" });

  assert.equal(login.loginFailed, true);
  assert.equal(login.deleteAnisetteDialogVisible, false);
  assert.equal(login.loginRequiresAnisetteDeletion, false);
  assert.equal(login.loginErr, "ERROR: incorrect password\n");
  assert.equal(calls.toastErrors.length, 1);
  assert.equal(calls.toastErrors[0][0], "ERROR: incorrect password\n");
  assert.equal(socket.closed, true);
});

test("only the standalone -29004 error code is recognized", () => {
  const { login } = loadHarness();

  assert.equal(login.isAnisetteDeleteError(SRP_ENVIRONMENT_MISMATCH), true);
  assert.equal(login.isAnisetteDeleteError("Authentication SRP error (-29004)"), true);
  assert.equal(login.isAnisetteDeleteError("error -29004"), true);
  assert.equal(login.isAnisetteDeleteError("error -290041"), false);
  assert.equal(login.isAnisetteDeleteError("error 29004"), false);
  assert.equal(login.isAnisetteDeleteError("error -129004"), false);
  assert.equal(login.isAnisetteDeleteError(null), false);
});

test("the error code is still recognized when the engine output arrives in chunks", () => {
  const { login, sockets } = loadHarness();
  const socket = startLogin(login, sockets);

  socket.onmessage({ data: "Authentication SRP err" });
  socket.onmessage({ data: "or -29004: environment mismatch\n" });
  socket.onmessage({ data: "Login Failed!" });

  assert.equal(login.deleteAnisetteDialogVisible, true);
  assert.equal(login.loginAttemptAccount, "user@example.com");
});

test("cancelling the prompt neither deletes nor retries", () => {
  const { login, calls, sockets } = loadHarness();
  const socket = startLogin(login, sockets);
  failLogin(socket, SRP_ENVIRONMENT_MISMATCH);
  assert.equal(login.deleteAnisetteDialogVisible, true);

  login.cancelAnisetteDelete();

  assert.equal(login.deleteAnisetteDialogVisible, false);
  assert.equal(login.loginRequiresAnisetteDeletion, false);
  assert.equal(login.loginAttemptAccount, "");
  assert.equal(login.loginFailed, true, "the login dialog keeps the failure and help link");
  assert.deepEqual(calls.remove, []);
  assert.equal(sockets.length, 1);

  login.onLoginSubmit();
  assert.equal(sockets.length, 2, "the user can still try logging in manually");
});

test("a failed delete keeps the prompt open and does not retry the login", async () => {
  const { login, calls, sockets } = loadHarness(() => Promise.reject(new Error("engine failed")));
  const socket = startLogin(login, sockets);
  failLogin(socket, SRP_ENVIRONMENT_MISMATCH);

  assert.equal(await login.confirmAnisetteDelete(), false);

  assert.deepEqual(calls.remove, [{ email: "user@example.com" }]);
  assert.equal(login.deleteAnisetteDialogVisible, true);
  assert.equal(login.deleteAnisetteLoading, false);
  assert.equal(login.loginLoading, false);
  assert.equal(sockets.length, 1);
  assert.equal(login.loginAttemptAccount, "user@example.com");
});

test("an unsuccessful delete response reports the localized failure and stays open", async () => {
  const { login, calls, sockets } = loadHarness(() => Promise.resolve({ data: false }));
  const socket = startLogin(login, sockets);
  failLogin(socket, SRP_ENVIRONMENT_MISMATCH);

  assert.equal(await login.confirmAnisetteDelete(), false);

  assert.equal(login.deleteAnisetteDialogVisible, true);
  assert.equal(login.deleteAnisetteLoading, false);
  assert.equal(sockets.length, 1);
  assert.equal(calls.toastErrors.length, 1);
  assert.equal(calls.toastErrors[0][0], "install.login_modal.delete_anisette.failed");
});

test("a repeated -29004 after the retry asks for confirmation again", async () => {
  const { login, calls, sockets } = loadHarness();
  const first = startLogin(login, sockets);
  failLogin(first, SRP_ENVIRONMENT_MISMATCH);
  await login.confirmAnisetteDelete();

  const retry = sockets.at(-1);
  retry.onopen();
  failLogin(retry, SRP_ENVIRONMENT_MISMATCH);

  assert.equal(calls.remove.length, 1, "the retry does not delete without a new confirmation");
  assert.equal(login.deleteAnisetteDialogVisible, true);
  assert.equal(login.deleteAnisetteLoading, false);
  assert.equal(login.loginAttemptAccount, "user@example.com");
  assert.equal(sockets.length, 2);
});

test("reopening login clears a pending delete prompt", () => {
  const { login, sockets } = loadHarness();
  const socket = startLogin(login, sockets);
  failLogin(socket, SRP_ENVIRONMENT_MISMATCH);
  assert.equal(login.deleteAnisetteDialogVisible, true);

  login.show("another@example.com");

  assert.equal(login.deleteAnisetteDialogVisible, false);
  assert.equal(login.deleteAnisetteLoading, false);
  assert.equal(login.loginRequiresAnisetteDeletion, false);
  assert.equal(login.loginAttemptAccount, "");
  assert.equal(login.loginFailed, false);
  assert.equal(login.loginForm.account, "another@example.com");
});

test("the confirmation dialog renders its localized message and wired actions", () => {
  const template = source.match(/<template>([\s\S]*?)<\/template>/)[1];
  const dialog = template.match(/<!-- Delete Anisette Modal -->([\s\S]*?)<\/dialog>/)[1];

  assert.ok(dialog.includes("deleteAnisetteDialogVisible"), "the delete dialog is controlled by its own state");
  assert.ok(dialog.includes('$t("install.login_modal.delete_anisette.title")'));
  assert.ok(dialog.includes('$t("install.login_modal.delete_anisette.message")'));
  assert.ok(dialog.includes('@click="cancelAnisetteDelete"'));
  assert.ok(dialog.includes('@click="confirmAnisetteDelete"'));
  assert.ok(dialog.includes(':disabled="deleteAnisetteLoading"'));
});

test("the Chinese prompt uses the requested -29004 wording", () => {
  const locale = JSON.parse(
    readFileSync(new URL("../../../locales/zh_cn.json", import.meta.url), "utf8"),
  );

  assert.equal(
    locale.install.login_modal.delete_anisette.message,
    "登录时出现 -29004 错误，Anisette 数据验证失败。是否删除旧的 Anisette 数据并重新登录？",
  );
});
