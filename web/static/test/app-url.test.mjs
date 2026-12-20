import assert from "node:assert/strict";
import test from "node:test";
import { wsUrl } from "../src/utils/app-url.mjs";

test("builds a ws URL at the server root", () => {
  assert.equal(wsUrl("ws/install", "http://192.168.1.10:9000/#/install/1"), "ws://192.168.1.10:9000/ws/install");
});

test("keeps a reverse-proxy path prefix and switches to wss on https", () => {
  assert.equal(
    wsUrl("ws/tools/scan", "https://ha.example.com/api/hassio_ingress/AbC123_tok/#/tools"),
    "wss://ha.example.com/api/hassio_ingress/AbC123_tok/ws/tools/scan",
  );
});

test("ignores a leading slash, the page query and the hash", () => {
  assert.equal(wsUrl("/ws/pair", "http://host/prefix/?lang=en#/pair/3"), "ws://host/prefix/ws/pair");
});
