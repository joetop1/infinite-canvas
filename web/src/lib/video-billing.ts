export type VideoBilling = {
    billingStatus?: "pending" | "payment_due" | "settled" | "void";
    reservedCredits?: number;
    credits?: number;
    billingFinalCredits?: number;
    billingAmountDue?: number;
    billingMultiplier?: number;
};

const points = (value: number | undefined) => typeof value === "number" && Number.isFinite(value) && value >= 0 ? `${value.toLocaleString("zh-CN", { maximumFractionDigits: 2 })} 点` : "待核对";

export function videoBillingSummary(task?: VideoBilling) {
    if (!task?.billingStatus) return null;
    const multiplier = typeof task.billingMultiplier === "number" && Number.isFinite(task.billingMultiplier) && task.billingMultiplier > 0 ? ` · 官方账单 × ${task.billingMultiplier} 倍` : "";
    if (task.billingStatus === "pending") return { label: "待官方账单结算", detail: `已预扣 ${points(task.reservedCredits ?? task.credits)}${multiplier}` };
    if (task.billingStatus === "payment_due") return { label: "余额不足待补扣", detail: `已收 ${points(task.credits)} · 尚需 ${points(task.billingAmountDue)}${multiplier}` };
    if (task.billingStatus === "settled") return { label: "已结算", detail: `合计 ${points(task.billingFinalCredits ?? task.credits)}${multiplier}` };
    if (task.billingStatus === "void") return { label: "计费已作废", detail: "此任务不再等待官方账单结算" };
    return null;
}

export function hasPendingVideoBilling(task?: VideoBilling) {
    return task?.billingStatus === "pending" || task?.billingStatus === "payment_due";
}

// Copy only public settlement fields; billing diagnostics never enter the UI.
export function videoBillingFields(task: VideoBilling): VideoBilling {
    return { billingStatus: task.billingStatus, reservedCredits: task.reservedCredits, credits: task.credits, billingFinalCredits: task.billingFinalCredits, billingAmountDue: task.billingAmountDue, billingMultiplier: task.billingMultiplier };
}
