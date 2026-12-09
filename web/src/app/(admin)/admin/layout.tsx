"use client";

import { AuditOutlined, FileTextOutlined, HomeOutlined, LogoutOutlined, PictureOutlined, SettingOutlined, ToolOutlined, TransactionOutlined, UserOutlined } from "@ant-design/icons";
import { Button, Flex, Layout, Menu, Typography, theme } from "antd";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import type { MouseEvent, ReactNode } from "react";
import { useEffect, useState } from "react";

import { UserStatusActions } from "@/components/layout/user-status-actions";
import { setAdminSettingsScope, useAdminSettingsScope, type AdminSettingsScope } from "@/hooks/use-admin-settings-scope";
import { adminLayoutStyle } from "@/lib/app-theme";
import { useUserStore } from "@/stores/use-user-store";

const settingsPath = "/admin/settings";
const settingsScopeLabels: Record<AdminSettingsScope, string> = { public: "公开配置", private: "私有配置", models: "模型管理" };

function selectSettingsScope(event: MouseEvent<HTMLAnchorElement>, scope: AdminSettingsScope) {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    setAdminSettingsScope(scope, "push");
}

const adminMenus = [
    { key: "/admin/users", icon: <UserOutlined />, label: "用户管理" },
    { key: "/admin/credit-logs", icon: <TransactionOutlined />, label: "算力点日志" },
    { key: "/admin/ai-logs", icon: <AuditOutlined />, label: "AI 日志" },
    { key: "/admin/prompts", icon: <FileTextOutlined />, label: "提示词管理" },
    { key: "/admin/skills", icon: <ToolOutlined />, label: "Skill 管理" },
    { key: "/admin/assets", icon: <PictureOutlined />, label: "素材库" },
];

export default function AdminLayout({ children }: { children: ReactNode }) {
    const { token: antToken } = theme.useToken();
    const router = useRouter();
    const pathname = usePathname();
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const logout = useUserStore((state) => state.clearSession);
    const isSettingsPage = pathname.startsWith(settingsPath);
    const settingsScope = useAdminSettingsScope();
    const [openKeys, setOpenKeys] = useState<string[]>(isSettingsPage ? [settingsPath] : []);
    const activeKey = isSettingsPage
        ? `${settingsPath}#${settingsScope}`
        : pathname.startsWith("/admin/assets")
          ? "/admin/assets"
          : pathname.startsWith("/admin/skills")
            ? "/admin/skills"
            : pathname.startsWith("/admin/prompts")
              ? "/admin/prompts"
              : pathname.startsWith("/admin/ai-logs")
                ? "/admin/ai-logs"
                : pathname.startsWith("/admin/credit-logs")
                  ? "/admin/credit-logs"
                  : pathname.startsWith("/admin/users")
                    ? "/admin/users"
                    : "";
    const pageTitle = isSettingsPage ? "系统设置" : pathname.startsWith("/admin/assets") ? "素材库管理" : pathname.startsWith("/admin/skills") ? "Skill 管理" : pathname.startsWith("/admin/prompts") ? "提示词管理" : pathname.startsWith("/admin/ai-logs") ? "AI 日志" : pathname.startsWith("/admin/credit-logs") ? "算力点日志" : "用户管理";

    useEffect(() => {
        if (isSettingsPage) setOpenKeys([settingsPath]);
    }, [isSettingsPage]);

    useEffect(() => {
        if (!isReady) return;
        if (!token) {
            router.replace("/login?redirect=/admin");
            return;
        }
        if (user?.role !== "admin") {
            router.replace("/");
        }
    }, [isReady, router, token, user?.role]);

    if (!isReady || !token || user?.role !== "admin") {
        return (
            <div style={{ display: "flex", minHeight: "100vh", alignItems: "center", justifyContent: "center", background: antToken.colorBgLayout }}>
                <span />
            </div>
        );
    }

    return (
        <Layout hasSider style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgLayout }}>
            <Layout.Sider width={adminLayoutStyle.siderWidth} style={{ height: "100vh", overflow: "hidden", background: antToken.colorBgContainer, borderRight: `1px solid ${antToken.colorBorder}` }}>
                <Flex vertical style={{ height: "100%" }}>
                    <Flex align="center" gap={12} style={{ flexShrink: 0, height: adminLayoutStyle.brandHeight, padding: "0 20px", borderBottom: `1px solid ${antToken.colorBorderSecondary}` }}>
                        <span aria-hidden style={{ display: "inline-block", width: 30, height: 30, background: antToken.colorText, WebkitMask: "url(/logo.svg) center / contain no-repeat", mask: "url(/logo.svg) center / contain no-repeat" }} />
                        <Typography.Text strong style={{ fontSize: 18, letterSpacing: 0 }}>
                            无限画布
                        </Typography.Text>
                    </Flex>
                    <Menu
                        mode="inline"
                        selectedKeys={activeKey ? [activeKey] : []}
                        openKeys={openKeys}
                        onOpenChange={setOpenKeys}
                        style={{ ...adminLayoutStyle.menu, flex: 1, minHeight: 0, overflowY: "auto" }}
                        items={[
                            ...adminMenus.map((item) => ({
                                ...item,
                                label: <Link href={item.key} style={{ color: "inherit" }}>{item.label}</Link>,
                                style: adminLayoutStyle.menuItem,
                            })),
                            {
                                key: settingsPath,
                                icon: <SettingOutlined />,
                                label: "系统设置",
                                children: (["public", "private", "models"] as const).map((scope) => {
                                    const key = `${settingsPath}#${scope}`;
                                    const label = settingsScopeLabels[scope];
                                    const linkStyle = { color: "inherit", display: "block" };
                                    return {
                                        key,
                                        label: pathname === settingsPath
                                            ? <a href={`#${scope}`} onClick={(event) => selectSettingsScope(event, scope)} style={linkStyle} aria-current={activeKey === key ? "location" : undefined}>{label}</a>
                                            : <Link href={key} style={linkStyle}>{label}</Link>,
                                        style: adminLayoutStyle.menuItem,
                                    };
                                }),
                            },
                        ]}
                    />
                    <Flex vertical gap={8} style={{ flexShrink: 0, padding: 12, borderTop: `1px solid ${antToken.colorBorder}`, background: antToken.colorBgContainer }}>
                        <Button block icon={<HomeOutlined />} href="/canvas" target="_blank" rel="noreferrer">
                            前往画布
                        </Button>
                        <Button block icon={<LogoutOutlined />} onClick={logout}>
                            退出登录
                        </Button>
                    </Flex>
                </Flex>
            </Layout.Sider>
            <Layout style={{ background: antToken.colorBgLayout }}>
                <Layout.Header
                    style={{ display: "flex", alignItems: "center", justifyContent: "space-between", height: adminLayoutStyle.headerHeight, padding: "0 24px", background: antToken.colorBgContainer, borderBottom: `1px solid ${antToken.colorBorder}` }}
                >
                    <Typography.Title level={5} style={{ margin: 0 }}>
                        {pageTitle}
                    </Typography.Title>
                    <Flex align="center" gap={4}>
                        <UserStatusActions showConfig={false} />
                    </Flex>
                </Layout.Header>
                <Layout.Content style={{ minHeight: 0, overflow: "auto" }}>{children}</Layout.Content>
            </Layout>
        </Layout>
    );
}
