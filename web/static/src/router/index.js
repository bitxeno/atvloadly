import { createRouter, createWebHashHistory } from "vue-router";
import {
  currentBundleURL,
  recoverFromStaleAssetLoadError,
} from "@/utils/stale-asset-recovery.mjs";

const routes = [
  {
    path: "/",
    component: () => import("@/page/layout.vue"),
    redirect: "/home",
    children: [
      {
        path: "home",
        name: "home",
        component: () => import("@/page/home/index.vue"),
      },
    ],
  },
  {
    path: "/add-device",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "add-device",
        component: () => import("@/page/add-device/index.vue"),
      },
    ],
  },
  {
    // Manual-IP pairing: the device was typed by IP (e.g. over Tailscale) and
    // its pairing port is discovered on the page.
    path: "/pair",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "pair-manual",
        component: () => import("@/page/pair/index.vue"),
      },
    ],
  },
  {
    path: "/pair/:id",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "pair",
        component: () => import("@/page/pair/index.vue"),
      },
    ],
  },
  {
    path: "/install/:id",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "install",
        component: () => import("@/page/install/index.vue"),
      },
    ],
  },
  {
    path: "/tools",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "tools",
        component: () => import("@/page/tools/index.vue"),
      },
    ],
  },
  {
    path: "/activity",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "activity",
        component: () => import("@/page/activity/index.vue"),
      },
    ],
  },
  {
    path: "/laboratory",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "laboratory",
        component: () => import("@/page/laboratory/index.vue"),
      },
    ],
  },
  {
    path: "/settings",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "settings",
        component: () => import("@/page/settings/index.vue"),
      },
    ],
  },
  {
    path: "/account",
    component: () => import("@/page/layout.vue"),
    children: [
      {
        path: "",
        name: "account",
        component: () => import("@/page/account/index.vue"),
      },
    ],
  },
];


const router = createRouter({
  history: createWebHashHistory(),
  routes,
});

router.onError((error) => {
  recoverFromStaleAssetLoadError(
    error,
    currentBundleURL(document, window.location),
    window.sessionStorage,
    () => window.location.reload(),
  );
});

export default router;
