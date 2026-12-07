"use client";

import { useSyncExternalStore } from "react";

export type AdminSettingsScope = "public" | "private";

const scopeChangeEvent = "canvas-admin-settings-scope";

function getScope(): AdminSettingsScope {
    return window.location.hash === "#private" ? "private" : "public";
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

export function setAdminSettingsScope(scope: AdminSettingsScope) {
    const hash = `#${scope}`;
    if (window.location.hash === hash) return;
    window.history.replaceState(window.history.state, "", hash);
    window.dispatchEvent(new Event(scopeChangeEvent));
}
