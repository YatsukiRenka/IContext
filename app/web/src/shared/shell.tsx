import { useState } from "react";
import type { ReactNode } from "react";
import {
  Badge, Button, NavDrawer, NavDrawerBody, NavDrawerFooter, NavDrawerHeader, NavItem, Tooltip,
} from "@fluentui/react-components";
import { LayerRegular, NavigationRegular, PanelLeftContractRegular } from "@fluentui/react-icons";
import { LiveBadge } from "./components";
import { formatVersionLabel } from "./format";
import { useI18n } from "./i18n";
import type { HealthState } from "./types";

export interface NavigationItem { id: string; label: string; icon: ReactNode; count?: number }

export function AppShell({ items, page, onNavigate, state, children, product = "服务端", version, serverID, mock, stateLabel, footer }: {
  items: NavigationItem[]; page: string; onNavigate(page: string): void;
  state: HealthState; children: ReactNode; product?: string; version: string; serverID?: string; mock?: boolean; stateLabel?: string; footer?: ReactNode;
}) {
  const { t } = useI18n();
  const [collapsed, setCollapsed] = useState(false);
  const stateText = t(stateLabel ?? { ok: "所有服务正常", degraded: "部分服务需关注", offline: "服务未连接", disabled: "服务已停用" }[state]);
  return <div className={"desktop-shell" + (collapsed ? " nav-collapsed" : "")}>
    <a className="skip-link" href="#page-content">{t("跳到主要内容")}</a>
    <NavDrawer open type="inline" selectedValue={page} tabbable
      className="app-nav" aria-label={t("主导航")}
      onNavItemSelect={(_, data) => { if (data.value) onNavigate(data.value); }}>
      <NavDrawerHeader className="nav-header">
        <div className="brand"><span className="brand-symbol" aria-hidden="true"><LayerRegular /></span>
          <div className="brand-text"><strong>IContext</strong><span>{t(product)}</span></div>
        </div>
        <Tooltip content={t(collapsed ? "展开导航" : "收起导航")} relationship="label">
          <Button appearance="subtle" className="nav-toggle" size="small" aria-label={t(collapsed ? "展开导航" : "收起导航")}
            aria-expanded={!collapsed} icon={collapsed ? <NavigationRegular /> : <PanelLeftContractRegular />}
            onClick={() => setCollapsed(!collapsed)} />
        </Tooltip>
      </NavDrawerHeader>
      <NavDrawerBody className="nav-body">
        <div className="nav-section-label">{t("工作空间")}</div>
        {items.map(item => <Tooltip key={item.id} content={t(item.label)} relationship="label" positioning="after" visible={collapsed ? undefined : false}>
          <NavItem value={item.id} icon={<span>{item.icon}</span>} className="app-nav-item" aria-label={t(item.label)} aria-current={page === item.id ? "page" : undefined}>
            <span className="nav-item-label">{t(item.label)}</span>
            {!collapsed && item.count !== undefined && <Badge appearance="tint" color="informative" size="small" className="nav-count">{item.count}</Badge>}
          </NavItem>
        </Tooltip>)}
      </NavDrawerBody>
      <NavDrawerFooter className="nav-footer">
        {footer}
        <Tooltip content={stateText} relationship="label" visible={collapsed ? undefined : false}>
          <div className="overall-pill" role="status" aria-label={stateText}>
            <LiveBadge state={state} pulse={state === "ok"}><span className="nav-status-label">{stateText}</span></LiveBadge>
          </div>
        </Tooltip>
        <div className="nav-machine"><span>{t(product === "客户端" ? "本机客户端" : "本机服务")}</span><span>v{formatVersionLabel(version.replace(/^v/, ""), t)}</span></div>
      </NavDrawerFooter>
    </NavDrawer>
    <div className="app-workspace">
      <div className="workspace-topline"><span>IContext <span className="topline-separator">/</span> {t(product)}</span>
        <div>{mock && <Badge className="preview-badge" appearance="outline" color="informative" size="small">{t("演示模式")}</Badge>}
          {serverID && <span className="topline-server">{t("服务器 ")}<span className="mono">{serverID.slice(0, 8)}</span></span>}</div>
      </div>
      <main className="page-content" id="page-content" tabIndex={-1}>
        <div className="page-transition" key={page}>{children}</div>
      </main>
    </div>
  </div>;
}
