import assert from "node:assert/strict";
import test from "node:test";
import { hasPendingVideoBilling, videoBillingFields, videoBillingSummary } from "./video-billing";

test("billing states expose reserve, settlement or outstanding amount without diagnostics", () => {
    assert.deepEqual(videoBillingSummary({ billingStatus: "pending", reservedCredits: 90, billingMultiplier: 1.5 }), { label: "待官方账单结算", detail: "已预扣 90 点 · 官方账单 × 1.5 倍" });
    assert.deepEqual(videoBillingSummary({ billingStatus: "payment_due", credits: 90, billingAmountDue: 15.5, billingMultiplier: 1.5 }), { label: "余额不足待补扣", detail: "已收 90 点 · 尚需 15.5 点 · 官方账单 × 1.5 倍" });
    assert.deepEqual(videoBillingSummary({ billingStatus: "settled", credits: 90, billingFinalCredits: 70.25, billingMultiplier: 1.5 }), { label: "已结算", detail: "合计 70.25 点 · 官方账单 × 1.5 倍" });
    assert.deepEqual(videoBillingSummary({ billingStatus: "settled", billingFinalCredits: 0 }), { label: "已结算", detail: "合计 0 点" });
    assert.equal(videoBillingSummary({ billingStatus: "void" })?.label, "计费已作废");
    assert.equal(videoBillingSummary({}), null);
    assert.equal(hasPendingVideoBilling({ billingStatus: "payment_due" }), true);
    assert.equal(hasPendingVideoBilling({ billingStatus: "settled" }), false);
    const task = { billingStatus: "pending" as const, reservedCredits: 10, billingError: "key=secret", apiKey: "secret" };
    assert.equal(JSON.stringify(videoBillingFields(task)).includes("secret"), false);
});
