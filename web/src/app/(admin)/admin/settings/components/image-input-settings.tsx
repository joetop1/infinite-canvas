"use client";

import { Flex, InputNumber, Select, Typography } from "antd";
import type { AdminImageInputMode, AdminImageInputPolicy } from "@/services/api/admin";

const videoMaxBytes = 15_000_000;
const defaultTasks = ["instance_segmentation", "metric_depth", "surface_normals"];
const taskLabels: Record<string, string> = {
    instance_segmentation: "实例分割",
    metric_depth: "深度图",
    surface_normals: "表面法线",
};

export const imageInputOptions: { value: AdminImageInputMode; label: string }[] = [
    { value: "image_edit", label: "提示词＋参考图编辑" },
    { value: "dense_perception", label: "单图＋图像感知任务" },
    { value: "video_to_image", label: "单段视频＋提示词生图" },
];

export function makeImageInputPolicy(mode: AdminImageInputMode, officialResolutions: string[], officialDefault: unknown): AdminImageInputPolicy {
    const defaultResolution = typeof officialDefault === "string" && officialResolutions.includes(officialDefault)
        ? officialDefault
        : officialResolutions[0] ?? (mode === "dense_perception" ? "2K" : "1K");
    return {
        mode,
        maxInputImages: mode === "video_to_image" ? 0 : 1,
        resolutions: [defaultResolution],
        defaultResolution,
        ...(mode === "dense_perception" ? { tasks: defaultTasks, defaultTask: "metric_depth" } : {}),
        ...(mode === "video_to_image" ? { maxVideoBytes: videoMaxBytes } : {}),
    };
}

export function imageInputPolicyError(policy: AdminImageInputPolicy) {
    if (!policy.resolutions.includes(policy.defaultResolution) || !policy.defaultResolution) return "请填写开放输出档位并选择默认档位";
    if (policy.mode === "dense_perception" && (!policy.defaultTask || !policy.tasks?.includes(policy.defaultTask))) return "请选择开放的感知任务和默认任务";
    if (policy.mode === "video_to_image" && (!policy.maxVideoBytes || policy.maxVideoBytes > videoMaxBytes)) return "请填写 0 到 15 MB 之间的原视频大小上限";
    return "";
}

export function ImageInputSettings({ policy, officialResolutions, officialTasks, onChange }: {
    policy: AdminImageInputPolicy;
    officialResolutions: string[];
    officialTasks: string[];
    onChange: (policy: AdminImageInputPolicy) => void;
}) {
    const resolutions = [...new Set([...officialResolutions, ...policy.resolutions])];
    const tasks = [...new Set([...defaultTasks, ...officialTasks, ...(policy.tasks ?? [])])];
    const taskOptions = (values: string[]) => values.map((value) => ({ value, label: taskLabels[value] ?? value }));
    return (
        <Flex vertical gap={12}>
            {policy.mode === "image_edit" && <label className="flex flex-wrap items-center gap-3">最多参考图片
                <InputNumber aria-label="最多参考图片" min={1} max={14} precision={0} value={policy.maxInputImages} onChange={(value) => onChange({ ...policy, maxInputImages: value ?? 1 })} />
            </label>}
            {policy.mode === "dense_perception" && <>
                <label className="flex flex-wrap items-center gap-3">开放任务
                    <Select aria-label="开放任务" className="min-w-52" mode="tags" options={taskOptions(tasks)} value={policy.tasks} onChange={(values) => {
                        const allowed = [...new Set(values.map((value) => value.trim()).filter(Boolean))];
                        onChange({ ...policy, tasks: allowed, defaultTask: policy.defaultTask && allowed.includes(policy.defaultTask) ? policy.defaultTask : allowed[0] });
                    }} />
                </label>
                <label className="flex flex-wrap items-center gap-3">默认任务
                    <Select aria-label="默认任务" className="min-w-36" options={taskOptions(policy.tasks ?? [])} value={policy.defaultTask} onChange={(value) => onChange({ ...policy, defaultTask: value })} />
                </label>
            </>}
            {policy.mode === "video_to_image" && <label className="flex flex-wrap items-center gap-3">单段视频大小上限（MB）
                <InputNumber aria-label="单段视频大小上限" min={0.01} max={15} precision={2} value={policy.maxVideoBytes ? policy.maxVideoBytes / 1_000_000 : null} onChange={(value) => onChange({ ...policy, maxVideoBytes: value ? Math.round(value * 1_000_000) : undefined })} />
            </label>}
            <label className="flex flex-wrap items-center gap-3">开放输出档位
                <Select aria-label="开放输出档位" className="min-w-52" mode="tags" placeholder="例如 1K、2K" options={resolutions.map((value) => ({ value, label: value }))} value={policy.resolutions} onChange={(values) => {
                    const allowed = [...new Map(values.map((value) => value.trim()).filter(Boolean).map((value) => [value.toLowerCase(), value])).values()];
                    onChange({ ...policy, resolutions: allowed, defaultResolution: allowed.includes(policy.defaultResolution) ? policy.defaultResolution : allowed[0] ?? "" });
                }} />
            </label>
            <label className="flex flex-wrap items-center gap-3">默认输出档位
                <Select aria-label="默认输出档位" className="min-w-32" options={policy.resolutions.map((value) => ({ value, label: value }))} value={policy.defaultResolution || undefined} onChange={(value) => onChange({ ...policy, defaultResolution: value })} />
            </label>
            <Typography.Text type="secondary">保存时会对照 Fal 官方规范校验输入和档位。每次生成一张图片。</Typography.Text>
        </Flex>
    );
}
