import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ComponentType } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Drawer, Tooltip } from 'antd';
import {
  ApiOutlined,
  CloseOutlined,
  ClusterOutlined,
  DashboardOutlined,
  DownOutlined,
  ExportOutlined,
  GlobalOutlined,
  ImportOutlined,
  LeftOutlined,
  LogoutOutlined,
  MenuOutlined,
  MoonOutlined,
  RightOutlined,
  SafetyOutlined,
  SearchOutlined,
  SettingOutlined,
  SunOutlined,
  SwapOutlined,
  TagsOutlined,
  TeamOutlined,
  ThunderboltFilled,
  ToolOutlined,
  UserSwitchOutlined,
} from '@ant-design/icons';

import { HttpUtil } from '@/utils';
import { formatPanelVersion } from '@/lib/panel-version';
import { pauseAnimationsUntilLeave, useTheme } from '@/hooks/useTheme';
import { useAllSettings } from '@/api/queries/useAllSettings';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { useAdmin } from '@/pg-ui/hooks/use-admin';
import { ensurePgAdminI18n } from '@/pg-ui/i18n/admin-pages-bridge';
import { canAccessRoute, hasPermission } from '@/pg-ui/utils/rbac';
import './AppSidebar.css';

const SIDEBAR_COLLAPSED_KEY = 'isSidebarCollapsed';
const LOGOUT_KEY = '__logout__';

ensurePgAdminI18n();

type IconName =
  | 'apidocs'
  | 'dashboard'
  | 'inbound'
  | 'team'
  | 'groups'
  | 'admins'
  | 'roles'
  | 'setting'
  | 'tool'
  | 'cluster'
  | 'hosts'
  | 'logout'
  | 'outbound'
  | 'routing';

type SubNavItem = {
  key: string;
  label: string;
  dotColor: string;
};

type NavItem = {
  key: string;
  icon: IconName;
  title: string;
  section: 'main' | 'workspace';
  dot?: boolean;
  children?: SubNavItem[];
};

const iconByName: Record<IconName, ComponentType> = {
  apidocs: ApiOutlined,
  dashboard: DashboardOutlined,
  inbound: ImportOutlined,
  team: TeamOutlined,
  groups: TagsOutlined,
  admins: UserSwitchOutlined,
  roles: SafetyOutlined,
  setting: SettingOutlined,
  tool: ToolOutlined,
  cluster: ClusterOutlined,
  hosts: GlobalOutlined,
  logout: LogoutOutlined,
  outbound: ExportOutlined,
  routing: SwapOutlined,
};

function readCollapsed(): boolean {
  try {
    return JSON.parse(localStorage.getItem(SIDEBAR_COLLAPSED_KEY) || 'false');
  } catch {
    return false;
  }
}

export default function AppSidebar() {
  const { t } = useTranslation();
  const { isDark, isUltra, toggleTheme, toggleUltra } = useTheme();
  const navigate = useNavigate();
  const { pathname, hash, search } = useLocation();
  const { allSetting } = useAllSettings();
  const { nodes: sidebarNodes } = useNodesQuery();
  const { admin } = useAdmin();
  const showSubFormats = !!(allSetting.subJsonEnable || allSetting.subClashEnable);

  const [collapsed, setCollapsed] = useState<boolean>(() => readCollapsed());
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const currentTheme: 'light' | 'dark' = isDark ? 'dark' : 'light';
  const panelVersion = formatPanelVersion(window.X_UI_CUR_VER || '');

  const canShowMenuKey = useCallback(
    (key: string) => {
      if (key === LOGOUT_KEY) return true;
      if (!admin) return false;
      return canAccessRoute(admin, key);
    },
    [admin],
  );

  const canReadSettings = !!admin && hasPermission(admin, 'settings', 'read');
  const canReadGeneralSettings = !!admin && hasPermission(admin, 'settings', 'read_general');

  const settingsChildren = useMemo<SubNavItem[]>(() => {
    const children: SubNavItem[] = [];
    if (canReadGeneralSettings) {
      children.push({
        key: '/settings#general',
        label: t('pages.settings.panelSettings'),
        dotColor: '#a3e635',
      });
    }
    if (canReadSettings) {
      children.push(
        { key: '/settings#security', label: t('pages.settings.securitySettings'), dotColor: '#f59e0b' },
        { key: '/settings#telegram', label: t('pages.settings.TGBotSettings'), dotColor: '#38bdf8' },
        { key: '/settings#email', label: t('pages.settings.emailSettings'), dotColor: '#a78bfa' },
        { key: '/settings#subscription', label: t('pages.settings.subSettings'), dotColor: '#fb7185' },
      );
      if (showSubFormats) {
        children.push({
          key: '/settings#subscription-formats',
          label: 'Sub Formats',
          dotColor: '#34d399',
        });
      }
    }
    return children;
  }, [t, showSubFormats, canReadSettings, canReadGeneralSettings]);

  const xrayChildren = useMemo<SubNavItem[]>(
    () => [
      { key: '/xray#basic', label: t('pages.xray.basicTemplate'), dotColor: '#a3e635' },
      { key: '/xray#balancer', label: t('pages.xray.Balancers'), dotColor: '#f59e0b' },
      { key: '/xray#dns', label: 'DNS', dotColor: '#38bdf8' },
      { key: '/xray#advanced', label: t('pages.xray.advancedTemplate'), dotColor: '#a78bfa' },
    ],
    [t],
  );

  const nodeChildren = useMemo<SubNavItem[]>(() => {
    const list: SubNavItem[] = [
      { key: '/nodes', label: t('menu.nodes', { defaultValue: 'Manage Nodes' }), dotColor: '#a855f7' },
      { key: '/inbounds?node=0', label: t('pages.inbounds.localPanel', { defaultValue: 'Local Panel' }), dotColor: '#38bdf8' },
    ];
    for (const n of sidebarNodes) {
      if (!n.enable || n.id <= 0) continue;
      const dotColor = n.status === 'online' ? '#4ade80' : '#f87171';
      const nodeName = n.name || `#${n.id}`;
      const label = n.latencyMs && n.latencyMs > 0 ? `${nodeName} (${n.latencyMs}ms)` : nodeName;
      list.push({
        key: `/inbounds?node=${n.id}`,
        label,
        dotColor,
      });
    }
    return list;
  }, [sidebarNodes, t]);

  const allNavItems = useMemo<NavItem[]>(
    () => [
      { key: '/', icon: 'dashboard', title: t('menu.dashboard'), section: 'main' },
      { key: '/inbounds', icon: 'inbound', title: t('menu.inbounds'), section: 'main' },
      { key: '/clients', icon: 'team', title: t('menu.clients'), section: 'main' },
      { key: '/groups', icon: 'groups', title: t('menu.groups'), section: 'main' },
      {
        key: '/nodes',
        icon: 'cluster',
        title: t('menu.nodes'),
        section: 'main',
        children: sidebarNodes.length > 0 ? nodeChildren : undefined,
      },
      { key: '/hosts', icon: 'hosts', title: t('menu.hosts', { defaultValue: 'Hosts' }), section: 'main', dot: true },
      { key: '/admins', icon: 'admins', title: t('admins.title', { defaultValue: 'Admins' }), section: 'workspace' },
      { key: '/admin-roles', icon: 'roles', title: t('adminRoles.title', { defaultValue: 'Admin Roles' }), section: 'workspace' },
      { key: '/outbound', icon: 'outbound', title: t('menu.outbounds'), section: 'workspace' },
      { key: '/routing', icon: 'routing', title: t('menu.routing'), section: 'workspace' },
      { key: '/settings', icon: 'setting', title: t('menu.settings'), section: 'workspace', children: settingsChildren },
      { key: '/xray', icon: 'tool', title: t('menu.xray'), section: 'workspace', children: xrayChildren },
      { key: '/api-docs', icon: 'apidocs', title: t('menu.apiDocs'), section: 'workspace' },
    ],
    [t, settingsChildren, xrayChildren, nodeChildren, sidebarNodes.length],
  );

  const visibleNavItems = useMemo(
    () => allNavItems.filter((item) => canShowMenuKey(item.key)),
    [allNavItems, canShowMenuKey],
  );

  const filteredNavItems = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return visibleNavItems;
    return visibleNavItems
      .map((item) => {
        const titleMatch = item.title.toLowerCase().includes(q);
        if (item.children && item.children.length > 0) {
          const matchedChildren = item.children.filter((c) => c.label.toLowerCase().includes(q));
          if (titleMatch) return item;
          if (matchedChildren.length > 0) return { ...item, children: matchedChildren };
          return null;
        }
        return titleMatch ? item : null;
      })
      .filter((x): x is NavItem => x !== null);
  }, [visibleNavItems, searchQuery]);

  const mainItems = useMemo(
    () => filteredNavItems.filter((item) => item.section === 'main'),
    [filteredNavItems],
  );
  const workspaceItems = useMemo(
    () => filteredNavItems.filter((item) => item.section === 'workspace'),
    [filteredNavItems],
  );

  const settingsActive = pathname === '/settings';
  const xrayActive = pathname === '/xray';
  const nodesActive = pathname === '/nodes' || (pathname === '/inbounds' && search.includes('node='));
  const selectedKey = settingsActive
    ? `/settings${hash || '#general'}`
    : xrayActive
      ? `/xray${hash || '#basic'}`
      : pathname === '/inbounds' && search.includes('node=')
        ? `/inbounds${search}`
        : pathname === ''
          ? '/'
          : pathname;

  const openSubmenu = settingsActive ? '/settings' : xrayActive ? '/xray' : nodesActive ? '/nodes' : null;
  const [openGroups, setOpenGroups] = useState<string[]>(() => (openSubmenu ? [openSubmenu] : []));

  useEffect(() => {
    if (openSubmenu) {
      setOpenGroups((keys) => (keys.includes(openSubmenu) ? keys : [...keys, openSubmenu]));
    }
  }, [openSubmenu]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (collapsed) {
          setCollapsed(false);
          localStorage.setItem(SIDEBAR_COLLAPSED_KEY, 'false');
        }
        window.setTimeout(() => searchInputRef.current?.focus(), 60);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [collapsed]);

  const toggleCollapsed = useCallback(() => {
    setCollapsed((prev) => {
      const next = !prev;
      localStorage.setItem(SIDEBAR_COLLAPSED_KEY, String(next));
      return next;
    });
  }, []);

  const toggleGroup = useCallback((key: string) => {
    setOpenGroups((prev) => (prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key]));
  }, []);

  const openLink = useCallback(
    async (key: string, closeDrawer?: boolean) => {
      if (key === LOGOUT_KEY) {
        await HttpUtil.post('/logout');
        window.location.href = window.X_UI_BASE_PATH || '/';
        return;
      }
      navigate(key);
      if (closeDrawer) setDrawerOpen(false);
    },
    [navigate],
  );

  const onNightModeToggle = useCallback(() => {
    pauseAnimationsUntilLeave('glass-night-toggle');
    if (isUltra) toggleUltra();
    toggleTheme();
  }, [isUltra, toggleUltra, toggleTheme]);

  const adminName = admin?.username || 'Admin';
  const adminInitial = adminName.charAt(0).toUpperCase();
  const adminSub = admin?.role?.name ? `@${admin.role.name}` : panelVersion || '@kashinet';

  const renderNavItem = (item: NavItem, isCollapsedView: boolean, closeDrawer?: boolean) => {
    const Icon = iconByName[item.icon];
    const hasChildren = !!(item.children && item.children.length > 0);
    const isGroupOpen = hasChildren && (openGroups.includes(item.key) || searchQuery.trim().length > 0);
    const isActive = hasChildren
      ? selectedKey.startsWith(`${item.key}#`) ||
        selectedKey === item.key ||
        (item.children?.some((c) => c.key === selectedKey) ?? false)
      : selectedKey === item.key;

    const handleRowClick = () => {
      if (hasChildren) {
        if (isCollapsedView) {
          setCollapsed(false);
          localStorage.setItem(SIDEBAR_COLLAPSED_KEY, 'false');
          if (!openGroups.includes(item.key)) toggleGroup(item.key);
        } else {
          toggleGroup(item.key);
        }
      } else {
        openLink(item.key, closeDrawer);
      }
    };

    const buttonEl = (
      <button
        type="button"
        className={`gs-item${isActive ? ' is-active' : ''}${isCollapsedView ? ' is-collapsed' : ''}`}
        onClick={handleRowClick}
      >
        <span className="gs-item-icon">
          <Icon />
        </span>
        {!isCollapsedView && <span className="gs-item-label">{item.title}</span>}
        {!isCollapsedView && item.dot && <span className="gs-lime-dot" aria-hidden="true" />}
        {isCollapsedView && item.dot && <span className="gs-lime-dot-mini" aria-hidden="true" />}
        {!isCollapsedView && hasChildren && (
          <span className={`gs-chevron${isGroupOpen ? ' is-open' : ''}`}>
            <DownOutlined />
          </span>
        )}
      </button>
    );

    return (
      <div key={item.key} className="gs-nav-group">
        {isCollapsedView ? (
          <Tooltip
            title={item.title}
            placement="right"
            rootClassName="gs-glass-tooltip"
            mouseEnterDelay={0.08}
          >
            {buttonEl}
          </Tooltip>
        ) : (
          buttonEl
        )}

        {!isCollapsedView && hasChildren && isGroupOpen && (
          <div className="gs-tree">
            {item.children!.map((child) => {
              const childActive = selectedKey === child.key;
              return (
                <button
                  key={child.key}
                  type="button"
                  className={`gs-tree-item${childActive ? ' is-active' : ''}`}
                  onClick={() => openLink(child.key, closeDrawer)}
                >
                  <span
                    className="gs-tree-dot"
                    style={{ backgroundColor: child.dotColor }}
                    aria-hidden="true"
                  />
                  <span className="gs-tree-label">{child.label}</span>
                </button>
              );
            })}
          </div>
        )}
      </div>
    );
  };

  const renderSidebarBody = (isCollapsedView: boolean, isMobileDrawer?: boolean) => (
    <div
      className={`gs-shell${isCollapsedView ? ' is-collapsed' : ''}${isDark ? ' is-night' : ''}${isMobileDrawer ? ' is-drawer' : ''}`}
    >
      {!isMobileDrawer && (
        <Tooltip
          title={isCollapsedView ? 'Expand' : 'Collapse'}
          placement="right"
          rootClassName="gs-glass-tooltip"
        >
          <button
            type="button"
            className="gs-edge-toggle"
            aria-label={isCollapsedView ? 'Expand sidebar' : 'Collapse sidebar'}
            onClick={toggleCollapsed}
          >
            {isCollapsedView ? <RightOutlined /> : <LeftOutlined />}
          </button>
        </Tooltip>
      )}

      {/* Header */}
      <div className="gs-header">
        <div className="gs-brand-badge" aria-hidden="true">
          <ThunderboltFilled />
        </div>
        {!isCollapsedView && (
          <div className="gs-brand-copy">
            <span className="gs-brand-title">KASHINET</span>
            <span className="gs-brand-sub">Proxy Workspace</span>
          </div>
        )}
        {isMobileDrawer && (
          <button
            type="button"
            className="gs-drawer-close"
            aria-label={t('close')}
            onClick={() => setDrawerOpen(false)}
          >
            <CloseOutlined />
          </button>
        )}
      </div>

      {/* Search */}
      <div className="gs-search-wrap">
        {isCollapsedView ? (
          <Tooltip title="Search (⌘K)" placement="right" rootClassName="gs-glass-tooltip">
            <button
              type="button"
              className="gs-search-collapsed-btn"
              aria-label="Search"
              onClick={() => {
                setCollapsed(false);
                localStorage.setItem(SIDEBAR_COLLAPSED_KEY, 'false');
                window.setTimeout(() => searchInputRef.current?.focus(), 80);
              }}
            >
              <SearchOutlined />
            </button>
          </Tooltip>
        ) : (
          <div className="gs-search-box">
            <SearchOutlined className="gs-search-icon" />
            <input
              ref={isMobileDrawer ? undefined : searchInputRef}
              type="text"
              className="gs-search-input"
              placeholder="Search menu..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') setSearchQuery('');
              }}
            />
            {searchQuery ? (
              <button
                type="button"
                className="gs-search-clear"
                aria-label="Clear search"
                onClick={() => setSearchQuery('')}
              >
                <CloseOutlined />
              </button>
            ) : (
              <kbd className="gs-kbd">⌘K</kbd>
            )}
          </div>
        )}
      </div>

      {/* Scrollable Nav */}
      <div className="gs-scroll">
        {mainItems.length > 0 && (
          <div className="gs-section">
            {!isCollapsedView && <div className="gs-section-label">MAIN</div>}
            {mainItems.map((item) => renderNavItem(item, isCollapsedView, isMobileDrawer))}
          </div>
        )}

        {mainItems.length > 0 && workspaceItems.length > 0 && <div className="gs-divider" />}

        {workspaceItems.length > 0 && (
          <div className="gs-section">
            {!isCollapsedView && <div className="gs-section-label">WORKSPACE</div>}
            {workspaceItems.map((item) => renderNavItem(item, isCollapsedView, isMobileDrawer))}
          </div>
        )}
      </div>

      {/* Footer: Night Mode Switch + Profile Pill */}
      <div className="gs-footer">
        <div className="gs-divider" />

        {isCollapsedView ? (
          <Tooltip
            title={isDark ? 'Night mode: ON' : 'Night mode: OFF'}
            placement="right"
            rootClassName="gs-glass-tooltip"
          >
            <button
              id="glass-night-toggle"
              type="button"
              className={`gs-item is-collapsed${isDark ? ' is-night-btn' : ''}`}
              aria-label="Toggle night mode"
              onClick={onNightModeToggle}
            >
              <span className="gs-item-icon">{isDark ? <MoonOutlined /> : <SunOutlined />}</span>
            </button>
          </Tooltip>
        ) : (
          <button
            id="glass-night-toggle"
            type="button"
            className="gs-night-row"
            onClick={onNightModeToggle}
          >
            <span className="gs-night-left">
              <span className="gs-item-icon">{isDark ? <MoonOutlined /> : <SunOutlined />}</span>
              <span className="gs-item-label">Night mode</span>
            </span>
            <span className={`gs-switch${isDark ? ' is-on' : ''}`} aria-hidden="true">
              <span className="gs-switch-thumb" />
            </span>
          </button>
        )}

        <div className={`gs-profile${isCollapsedView ? ' is-collapsed' : ''}`}>
          <Tooltip
            title={isCollapsedView ? `${adminName} — ${t('logout')}` : undefined}
            placement="right"
            rootClassName="gs-glass-tooltip"
          >
            <div
              className="gs-avatar"
              onClick={isCollapsedView ? () => openLink(LOGOUT_KEY, isMobileDrawer) : undefined}
              role={isCollapsedView ? 'button' : undefined}
              tabIndex={isCollapsedView ? 0 : undefined}
            >
              <span>{adminInitial}</span>
              <span className="gs-online-dot" aria-hidden="true" />
            </div>
          </Tooltip>
          {!isCollapsedView && (
            <>
              <div className="gs-profile-meta">
                <span className="gs-profile-name">{adminName}</span>
                <span className="gs-profile-sub">{adminSub}</span>
              </div>
              <Tooltip title={t('logout')} placement="top" rootClassName="gs-glass-tooltip">
                <button
                  type="button"
                  className="gs-logout-btn"
                  aria-label={t('logout')}
                  onClick={() => openLink(LOGOUT_KEY, isMobileDrawer)}
                >
                  <LogoutOutlined />
                </button>
              </Tooltip>
            </>
          )}
        </div>
      </div>
    </div>
  );

  return (
    <div className={`ant-sidebar gs-sidebar-host${collapsed ? ' is-collapsed' : ''}`}>
      <aside className={`gs-desktop-aside${collapsed ? ' is-collapsed' : ''}`}>
        {renderSidebarBody(collapsed, false)}
      </aside>

      <Drawer
        placement="left"
        closable={false}
        open={drawerOpen}
        rootClassName={`gs-mobile-drawer ${currentTheme}`}
        size={272}
        styles={{
          wrapper: { padding: 0, background: 'transparent', boxShadow: 'none' },
          body: { padding: 10, display: 'flex', flexDirection: 'column', height: '100%', background: 'transparent' },
          header: { display: 'none' },
        }}
        onClose={() => setDrawerOpen(false)}
      >
        {renderSidebarBody(false, true)}
      </Drawer>

      {!drawerOpen && (
        <button
          className="drawer-handle"
          type="button"
          aria-label={t('menu.openMenu')}
          onClick={() => setDrawerOpen(true)}
        >
          <MenuOutlined />
        </button>
      )}
    </div>
  );
}
