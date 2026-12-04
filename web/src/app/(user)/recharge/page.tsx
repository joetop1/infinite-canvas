"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Alert, App, Button, Card, Empty, Input, Space, Spin, Table, Typography } from "antd";
import Link from "next/link";
import { confirmRecharge, fetchRechargeInfo, type RechargeInfo } from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

export default function RechargePage() {
    const token = useUserStore((state) => state.token);
    const ready = useUserStore((state) => state.isReady);
    if (!ready) return <Spin style={{ margin: 40 }} />;
    if (!token) return <Card title="算力点充值" style={{ margin: 24 }}><Typography.Paragraph>请先登录画布。</Typography.Paragraph><Link href="/login?redirect=%2Frecharge">前往登录</Link></Card>;
    return <RechargePanel key={token} token={token} />;
}

function RechargePanel({ token }: { token: string }) {
    const { message } = App.useApp();
    const [data, setData] = useState<RechargeInfo>();
    const [error, setError] = useState("");
    const [paymentId, setPaymentId] = useState("");
    const [checking, setChecking] = useState(false);
    const active = useRef(true);
    const load = useCallback(async () => {
        const value = await fetchRechargeInfo(token);
        if (active.current && useUserStore.getState().token === token) { setData(value); setError(""); const current = useUserStore.getState().user; if (current) useUserStore.setState({ user: { ...current, credits: value.balance } }); }
    }, [token]);
    const confirm = useCallback(async (id: string) => {
        if (!id.trim()) return;
        setChecking(true);
        try {
            await confirmRecharge(token, id.trim());
            if (!active.current || useUserStore.getState().token !== token) return;
            message.success("付款已核实并入账，同一笔交易不会重复加点");
            await load();
            await useUserStore.getState().hydrateUser();
        } catch (error) {
            if (active.current) message.error(error instanceof Error ? error.message : "付款核对失败，请稍后重试");
        } finally { if (active.current) setChecking(false); }
    }, [token, message, load]);
    useEffect(() => {
        active.current = true;
        void load().catch((error) => { if (active.current) setError(error.message); });
        const params = new URLSearchParams(window.location.search);
        const owner = params.get("transactionOwner"), name = params.get("transactionName");
        if (owner && name) { const id = `${owner}/${name}`; setPaymentId(id); void confirm(id); window.history.replaceState(null, "", "/recharge"); }
        const interval = setInterval(() => { if (!document.hidden) void load().catch(() => undefined); }, 15000);
        return () => { active.current = false; clearInterval(interval); };
    }, [load, confirm]);
    return <main className="mx-auto h-full w-full max-w-5xl space-y-6 overflow-y-auto p-6">
        <Typography.Title level={2}>算力点充值</Typography.Title>
        {error ? <Alert type="error" title={error} action={<Button onClick={() => void load().catch((error) => setError(error.message))}>重试</Button>} /> : null}
        {!data ? <Spin /> : <>
            <Typography.Paragraph>当前余额：<strong>{data.balance.toLocaleString()}</strong> 算力点</Typography.Paragraph>
            {!data.enabled ? <Alert type="info" title="充值暂未开放，请联系管理员。" /> : !data.eligible ? <Alert type="warning" title="请使用 Casdoor 登录画布，并用同一 Casdoor 账号付款。已有账号暂不支持合并余额。" /> : <>
                <Typography.Paragraph type="secondary">购买后自动到账。请使用当前画布对应的 Casdoor 账号付款；若未到账，可在下方核对交易。</Typography.Paragraph>
                <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">{data.packages.map((pack) => <Card key={pack.product} title={pack.name}>
                    <Typography.Title level={3}>{pack.credits.toLocaleString()} 点</Typography.Title>
                    <Typography.Paragraph>{pack.currency} {(pack.priceMinor / 100).toFixed(2)}</Typography.Paragraph>
                    <Button type="primary" href={pack.url} target="_blank" rel="noopener noreferrer">前往 Casdoor 支付</Button>
                </Card>)}</div>
                {!data.packages.length ? <Empty description="暂无在售套餐" /> : null}
            </>}
            <Card title="付款到账核对">
                <Typography.Paragraph type="secondary">填写 Casdoor 交易编号（组织/交易名称）。仅核对当前账号的已付款交易，不会再次付款。</Typography.Paragraph>
                <Space.Compact style={{ width: "100%" }}><Input value={paymentId} onChange={(event) => setPaymentId(event.target.value)} placeholder="组织/交易名称" /><Button loading={checking} disabled={!data.eligible || !data.enabled || !paymentId.trim()} onClick={() => void confirm(paymentId)}>核对到账</Button></Space.Compact>
            </Card>
            <Card title="充值记录"><Table rowKey="id" dataSource={data.receipts} pagination={{ pageSize: 10 }} scroll={{ x: 600 }} columns={[
                { title: "到账时间", dataIndex: "createdAt", render: (value: string) => new Date(value).toLocaleString() },
                { title: "套餐", dataIndex: "packageName" }, { title: "到账点数", dataIndex: "credits" },
                { title: "金额", render: (_, row) => `${row.currency} ${(row.priceMinor / 100).toFixed(2)}` },
                { title: "交易编号", dataIndex: "paymentId" },
            ]} /></Card>
        </>}
    </main>;
}
