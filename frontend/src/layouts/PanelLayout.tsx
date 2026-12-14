import { ConfigProvider, Layout } from 'antd';
import { Outlet } from 'react-router-dom';

import { useWebSocketBridge } from '@/api/websocketBridge';
import { usePageTitle } from '@/hooks/usePageTitle';
import { useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';

export default function PanelLayout() {
  useWebSocketBridge();
  usePageTitle();
  const { antdThemeConfig } = useTheme();

  return (
    <ConfigProvider theme={antdThemeConfig}>
      <Layout hasSider style={{ minHeight: '100vh', flexDirection: 'row' }}>
        <AppSidebar />
        <Layout style={{ minWidth: 0, flex: '1 1 auto' }}>
          <Outlet />
        </Layout>
      </Layout>
    </ConfigProvider>
  );
}
