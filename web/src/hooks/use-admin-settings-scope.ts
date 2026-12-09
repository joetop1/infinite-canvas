"use client";

import { useSyncExternalStore } from "react";

export type AdminSettingsConfigScope = "public" | "private";
export type AdminSettingsScope = AdminSettingsConfigScope | "models";

const scopeChangeEvent = "canvas-admin-settings-scope";

function getScope(): AdminSettingsScope {
    if (window.location.hash === "#private") return "private";
    if (window.location.hash === "#models") return "models";
    return "public";
}

function subscribeToScope(callback: () => void) {
    window.addEventListener("hashchange", callback);
    window.addEventListener("popstate", callback);
    window.addEventListener(scopeChangeEvent, callback);
    return () => {
        window.removeEventListener("hashchange", callback);
        window.removeEventListener("popstate", callback);
        window.removeEventListener(scopeChangeEvent, callback);
    };
}

export function useAdminSettingsScope() {
    return useSyncExternalStore<AdminSettingsScope>(subscribeToScope, getScope, () => "public");
}

export function setAdminSettingsScope(scope: AdminSettingsScope, historyMode: "push" | "replace" = "replace") {
    const hash = `#${scope}`;
    if (window.location.hash === hash) return;
    // Keep Next's route state so Back can restore this page from another admin route.
    const update = historyMode === "push" ? "pushState" : "replaceState";
    window.history[update](window.history.state, "", hash);
    window.dispatchEvent(new Event(scopeChangeEvent));
}
