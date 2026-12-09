"use client";

import { DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import { App, Button, Flex, Form, InputNumber, Modal, Select, Typography } from "antd";
import type { AdminImageBillingRule, AdminImagePricing } from "@/services/api/admin";
import { billingRuleOptions, imagePricingError } from "../pricing-rules";

type ImagePricingSettingsProps = {
    model: string;
    rule: AdminImageBillingRule;
    value?: AdminImagePricing;
    onApply: (pricing: AdminImagePricing) => void;
    onCancel: () => void;
};

export function ImagePricingSettings({ model, rule, value, onApply, onCancel }: ImagePricingSettingsProps) {
    const { message } = App.useApp();
    const [form] = Form.useForm<AdminImagePricing>();
    const tiers = Form.useWatch("tiers", form) ?? [];
    const namedSizes = [...new Set(tiers.flatMap((tier) => tier?.sizes ?? []))];
    const resultCount = rule === "image_result_count";
    const hasInputFee = rule !== "image_pixels";

    const submit = (values: AdminImagePricing) => {
        const imagePricing = {
            tiers: values.tiers.map(({ maxPixels, credits, sizes }) => ({
                maxPixels,
                credits,
                ...(sizes?.length ? { sizes: sizes.map((size) => size.trim()) } : {}),
            })).sort((first, second) => first.maxPixels - second.maxPixels),
            ...(values.defaultSize ? { defaultSize: values.defaultSize } : {}),
            ...(hasInputFee ? { inputImageCredits: values.inputImageCredits } : {}),
            ...(resultCount ? { maxOutputImages: values.maxOutputImages } : {}),
        };
        const error = imagePricingError(rule, imagePricing);
        if (error) {
            message.error(error);
            return;
        }
        onApply(imagePricing);
    };

    return (
        <Modal
            open
            title={billingRuleOptions.find((option) => option.value === rule)?.label}
            width={840}
            okText="应用到表单"
            onOk={() => form.submit()}
            onCancel={onCancel}
        >
            <Typography.Paragraph copyable>{model}</Typography.Paragraph>
            <Typography.Paragraph type="secondary">
                像素数量等于宽 × 高，匹配能覆盖该数量的最小上限。官方尺寸值用于匹配渠道的枚举参数。
            </Typography.Paragraph>
            <Form form={form} layout="vertical" initialValues={value ?? { tiers: [{}] }} onFinish={submit}>
                <Form.List name="tiers">
                    {(fields, { add, remove }) => (
                        <>
                            {fields.map(({ key, name }) => (
                                <div key={key} className="grid grid-cols-[1fr_1fr_auto] gap-x-3 sm:grid-cols-[1fr_1fr_2fr_auto]">
                                    <Form.Item label="像素上限" name={[name, "maxPixels"]} rules={[{ required: true, message: "请填写像素上限" }]}>
                                        <InputNumber min={1} max={Number.MAX_SAFE_INTEGER} precision={0} className="!w-full" />
                                    </Form.Item>
                                    <Form.Item label="单价（点 / 张）" name={[name, "credits"]} rules={[{ required: true, message: "请填写单价" }]}>
                                        <InputNumber min={0.0001} max={1_000_000} precision={4} step={0.01} className="!w-full" />
                                    </Form.Item>
                                    <Form.Item label="官方尺寸值" name={[name, "sizes"]} className="col-span-2 row-start-2 sm:col-span-1 sm:row-start-auto">
                                        <Select mode="tags" tokenSeparators={[",", "，", " "]} placeholder="例如 auto_2K，回车确认" />
                                    </Form.Item>
                                    <Button className="col-start-3 row-start-1 mt-7 sm:col-start-4" danger type="text" icon={<DeleteOutlined />} aria-label={`删除价格档 ${name + 1}`} disabled={fields.length === 1} onClick={() => remove(name)} />
                                </div>
                            ))}
                            <Button type="dashed" block icon={<PlusOutlined />} onClick={() => add({})}>添加像素档位</Button>
                        </>
                    )}
                </Form.List>
                <Flex gap={12} wrap className="mt-4">
                    <Form.Item label="默认官方尺寸" name="defaultSize" extra="官方请求未传尺寸或仅传 auto 时使用" className="min-w-48">
                        <Select allowClear placeholder="选填" options={namedSizes.map((size) => ({ value: size }))} />
                    </Form.Item>
                    {hasInputFee && (
                        <Form.Item label="输入图片附加费（点 / 张）" name="inputImageCredits" extra={resultCount ? "每次任务只计算一次输入图费" : "每张输出按参考图数量收取"} rules={[{ required: true, message: "请填写输入图片附加费" }]}>
                            <InputNumber min={0.0001} max={1_000_000} precision={4} step={0.01} className="!w-full" />
                        </Form.Item>
                    )}
                    {resultCount && (
                        <Form.Item label="最多输出张数" name="maxOutputImages" extra="包含底图。按上限预扣，完成后按实际返回张数结算" rules={[{ required: true, message: "请填写输出上限" }]}>
                            <InputNumber min={1} max={100} precision={0} className="!w-full" />
                        </Form.Item>
                    )}
                </Flex>
            </Form>
        </Modal>
    );
}
