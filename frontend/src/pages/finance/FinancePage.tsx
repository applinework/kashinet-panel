import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  ConfigProvider,
  Form,
  Input,
  InputNumber,
  Modal,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  DollarOutlined,
  EditOutlined,
  SendOutlined,
  WalletOutlined,
} from '@ant-design/icons';
import { HttpUtil } from '@/utils';
import { useTheme } from '@/hooks/useTheme';
import { useAdmin } from '@/pg-ui/hooks/use-admin';

interface WalletRow {
  id: number;
  username: string;
  roleId: number;
  roleName: string;
  ownerRole: boolean;
  status: string;
  walletEnabled: boolean;
  walletBalance: number;
  currency: string;
  pricePerGb: number;
  pricePerAccount: number;
  expireAt: number;
  profileTitle: string;
  supportUrl: string;
  brandLogoUrl: string;
  brandGuideUrl: string;
}

interface RolePricingRow {
  id: number;
  name: string;
  slug: string;
  ownerRole: boolean;
  pricePerGb: number;
  pricePerAccount: number;
  currency: string;
}

interface WalletTx {
  id: number;
  adminId: number;
  type: string;
  amount: number;
  balanceAfter: number;
  clientEmail: string;
  note: string;
  createdAt: number;
}

interface AuditLogRow {
  id: number;
  adminId: number;
  adminUsername: string;
  action: string;
  target: string;
  details: string;
  sentAt: number;
  createdAt: number;
}

interface ApiMsg<T = unknown> {
  success?: boolean;
  msg?: string;
  obj?: T;
}

export default function FinancePage() {
  const { antdThemeConfig } = useTheme();
  const { admin } = useAdmin();
  const isOwner = Boolean(admin?.role?.is_owner);
  const [messageApi, messageContextHolder] = message.useMessage();

  const [loading, setLoading] = useState(false);
  const [wallets, setWallets] = useState<WalletRow[]>([]);
  const [roles, setRoles] = useState<RolePricingRow[]>([]);
  const [txs, setTxs] = useState<WalletTx[]>([]);
  const [auditLogs, setAuditLogs] = useState<AuditLogRow[]>([]);
  const [auditActive, setAuditActive] = useState(false);
  const [myWallet, setMyWallet] = useState<WalletRow | null>(null);

  const [adjustTarget, setAdjustTarget] = useState<WalletRow | null>(null);
  const [adjustAmount, setAdjustAmount] = useState<number>(0);
  const [adjustNote, setAdjustNote] = useState('');

  const [billingTarget, setBillingTarget] = useState<WalletRow | null>(null);
  const [billingWalletEnabled, setBillingWalletEnabled] = useState(false);
  const [billingExpireAt, setBillingExpireAt] = useState(0);
  const [billingCurrency, setBillingCurrency] = useState('IRT');
  const [billingTitle, setBillingTitle] = useState('');
  const [billingSupport, setBillingSupport] = useState('');
  const [billingLogo, setBillingLogo] = useState('');
  const [billingGuide, setBillingGuide] = useState('');

  const [pricingTarget, setPricingTarget] = useState<RolePricingRow | null>(null);
  const [pricePerGb, setPricePerGb] = useState(0);
  const [pricePerAccount, setPricePerAccount] = useState(0);
  const [pricingCurrency, setPricingCurrency] = useState('IRT');

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      if (!isOwner) {
        const res = (await HttpUtil.get('/panel/api/finance/my', undefined, {
          silent: true,
        })) as ApiMsg<{ wallet: WalletRow; transactions: WalletTx[] }>;
        if (res?.success && res.obj) {
          setMyWallet(res.obj.wallet);
          setTxs(res.obj.transactions || []);
        }
        return;
      }
      const [wRes, rRes, tRes, aRes] = await Promise.all([
        HttpUtil.get('/panel/api/finance/wallets', undefined, { silent: true }) as Promise<ApiMsg<WalletRow[]>>,
        HttpUtil.get('/panel/api/finance/roles', undefined, { silent: true }) as Promise<ApiMsg<RolePricingRow[]>>,
        HttpUtil.get('/panel/api/finance/transactions?limit=150', undefined, { silent: true }) as Promise<ApiMsg<WalletTx[]>>,
        HttpUtil.get('/panel/api/finance/auditLogs?limit=150', undefined, { silent: true }) as Promise<ApiMsg<{ active: boolean; logs: AuditLogRow[] }>>,
      ]);
      if (wRes?.success) setWallets(wRes.obj || []);
      if (rRes?.success) setRoles(rRes.obj || []);
      if (tRes?.success) setTxs(tRes.obj || []);
      if (aRes?.success && aRes.obj) {
        setAuditActive(Boolean(aRes.obj.active));
        setAuditLogs(aRes.obj.logs || []);
      }
    } finally {
      setLoading(false);
    }
  }, [isOwner]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const submitAdjust = async () => {
    if (!adjustTarget) return;
    const res = (await HttpUtil.post(
      `/panel/api/finance/wallets/${adjustTarget.id}/adjust`,
      { amount: adjustAmount, type: adjustAmount >= 0 ? 'topup' : 'adjust', note: adjustNote },
      { headers: { 'Content-Type': 'application/json' }, silent: true },
    )) as ApiMsg;
    if (res?.success) {
      messageApi.success(res.msg || 'Wallet updated');
      setAdjustTarget(null);
      setAdjustAmount(0);
      setAdjustNote('');
      void loadAll();
    } else {
      messageApi.error(res?.msg || 'Failed to update wallet');
    }
  };

  const submitBilling = async () => {
    if (!billingTarget) return;
    const res = (await HttpUtil.post(
      `/panel/api/finance/wallets/${billingTarget.id}/billing`,
      {
        walletEnabled: billingWalletEnabled,
        expireAt: billingExpireAt,
        currency: billingCurrency,
        profileTitle: billingTitle,
        supportUrl: billingSupport,
        brandLogoUrl: billingLogo,
        brandGuideUrl: billingGuide,
      },
      { headers: { 'Content-Type': 'application/json' }, silent: true },
    )) as ApiMsg;
    if (res?.success) {
      messageApi.success(res.msg || 'Saved');
      setBillingTarget(null);
      void loadAll();
    } else {
      messageApi.error(res?.msg || 'Failed to save');
    }
  };

  const submitPricing = async () => {
    if (!pricingTarget) return;
    const res = (await HttpUtil.post(
      `/panel/api/finance/roles/${pricingTarget.id}/pricing`,
      { pricePerGb, pricePerAccount, currency: pricingCurrency },
      { headers: { 'Content-Type': 'application/json' }, silent: true },
    )) as ApiMsg;
    if (res?.success) {
      messageApi.success(res.msg || 'Role pricing saved');
      setPricingTarget(null);
      void loadAll();
    } else {
      messageApi.error(res?.msg || 'Failed to save pricing');
    }
  };

  const sendAuditNow = async () => {
    const res = (await HttpUtil.post('/panel/api/finance/auditLogs/sendNow', undefined, {
      headers: { 'Content-Type': 'application/json' },
      silent: true,
    })) as ApiMsg<{ sent: number }>;
    if (res?.success) {
      messageApi.success(`Sent ${res.obj?.sent ?? 0} audit log entries to Telegram`);
      void loadAll();
    } else {
      messageApi.error(res?.msg || 'Failed to send audit logs');
    }
  };

  const openBilling = (row: WalletRow) => {
    setBillingTarget(row);
    setBillingWalletEnabled(row.walletEnabled);
    setBillingExpireAt(row.expireAt || 0);
    setBillingCurrency(row.currency || 'IRT');
    setBillingTitle(row.profileTitle || '');
    setBillingSupport(row.supportUrl || '');
    setBillingLogo(row.brandLogoUrl || '');
    setBillingGuide(row.brandGuideUrl || '');
  };

  if (!isOwner) {
    return (
      <ConfigProvider theme={antdThemeConfig}>
        {messageContextHolder}
        <Space orientation="vertical" size="large" style={{ width: '100%' }}>
          <Card title={<Space><WalletOutlined /> My Reseller Wallet</Space>} loading={loading}>
            <Space size="large" wrap>
              <div>
                <Typography.Text type="secondary">Balance</Typography.Text>
                <Typography.Title level={3} style={{ margin: 0 }}>
                  {myWallet ? `${myWallet.walletBalance.toLocaleString()} ${myWallet.currency}` : '—'}
                </Typography.Title>
              </div>
              <div>
                <Typography.Text type="secondary">Wallet Billing</Typography.Text>
                <div>{myWallet?.walletEnabled ? <Tag color="green">Active</Tag> : <Tag>Disabled</Tag>}</div>
              </div>
              <div>
                <Typography.Text type="secondary">Account Expiry</Typography.Text>
                <div>{myWallet && myWallet.expireAt > 0 ? new Date(myWallet.expireAt).toLocaleDateString() : 'Unlimited'}</div>
              </div>
            </Space>
          </Card>
          <Card title="My Transaction Ledger">
            <Table
              rowKey="id"
              dataSource={txs}
              size="small"
              columns={[
                { title: 'Type', dataIndex: 'type' },
                { title: 'Amount', dataIndex: 'amount', render: (v: number) => <Tag color={v >= 0 ? 'green' : 'red'}>{v}</Tag> },
                { title: 'Balance After', dataIndex: 'balanceAfter' },
                { title: 'Client', dataIndex: 'clientEmail' },
                { title: 'Note', dataIndex: 'note' },
                { title: 'Time', dataIndex: 'createdAt', render: (v: number) => new Date(v).toLocaleString() },
              ]}
            />
          </Card>
        </Space>
      </ConfigProvider>
    );
  }

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <Card
        title={<Space><DollarOutlined /> Finance, Billing & White-Label Suite</Space>}
        extra={<Button onClick={loadAll} loading={loading}>Refresh</Button>}
      >
        <Tabs
          items={[
            {
              key: 'wallets',
              label: 'Wallets & Expiry',
              children: (
                <Table
                  rowKey="id"
                  loading={loading}
                  dataSource={wallets}
                  scroll={{ x: true }}
                  columns={[
                    { title: 'Admin', dataIndex: 'username' },
                    { title: 'Role', dataIndex: 'roleName' },
                    {
                      title: 'Wallet',
                      dataIndex: 'walletEnabled',
                      render: (v: boolean) => (v ? <Tag color="green">Enabled</Tag> : <Tag>Off</Tag>),
                    },
                    {
                      title: 'Balance',
                      render: (_: unknown, r: WalletRow) => `${r.walletBalance.toLocaleString()} ${r.currency}`,
                    },
                    {
                      title: 'Expiry',
                      dataIndex: 'expireAt',
                      render: (v: number) =>
                        v > 0 ? <Tag color={v <= Date.now() ? 'red' : 'blue'}>{new Date(v).toLocaleDateString()}</Tag> : <Tag>Unlimited</Tag>,
                    },
                    {
                      title: 'Actions',
                      render: (_: unknown, r: WalletRow) => (
                        <Space>
                          <Button size="small" type="primary" onClick={() => { setAdjustTarget(r); setAdjustAmount(0); setAdjustNote(''); }}>
                            Top-up / Adjust
                          </Button>
                          <Button size="small" icon={<EditOutlined />} onClick={() => openBilling(r)}>
                            Settings
                          </Button>
                        </Space>
                      ),
                    },
                  ]}
                />
              ),
            },
            {
              key: 'pricing',
              label: 'Role Pricing',
              children: (
                <Table
                  rowKey="id"
                  loading={loading}
                  dataSource={roles}
                  columns={[
                    { title: 'Role', dataIndex: 'name' },
                    { title: 'Price / GB', dataIndex: 'pricePerGb' },
                    { title: 'Price / Account', dataIndex: 'pricePerAccount' },
                    { title: 'Currency', dataIndex: 'currency' },
                    {
                      title: 'Action',
                      render: (_: unknown, r: RolePricingRow) => (
                        <Button
                          size="small"
                          disabled={r.ownerRole}
                          onClick={() => {
                            setPricingTarget(r);
                            setPricePerGb(r.pricePerGb || 0);
                            setPricePerAccount(r.pricePerAccount || 0);
                            setPricingCurrency(r.currency || 'IRT');
                          }}
                        >
                          Edit Pricing
                        </Button>
                      ),
                    },
                  ]}
                />
              ),
            },
            {
              key: 'branding',
              label: 'White-Label Sub',
              children: (
                <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                  <Alert
                    type="info"
                    showIcon
                    title="Privacy-Safe White-Label Branding"
                    description="Only explicitly configured Brand Title, Logo URL, Support URL, and Guide URL are shown on a reseller's subscription page. Reseller usernames are NEVER exposed."
                  />
                  <Table
                    rowKey="id"
                    loading={loading}
                    dataSource={wallets}
                    scroll={{ x: true }}
                    columns={[
                      { title: 'Admin', dataIndex: 'username' },
                      { title: 'Brand Title', dataIndex: 'profileTitle', render: (v: string) => v || '—' },
                      { title: 'Support URL', dataIndex: 'supportUrl', render: (v: string) => v || '—' },
                      { title: 'Logo URL', dataIndex: 'brandLogoUrl', render: (v: string) => v || '—' },
                      { title: 'Guide URL', dataIndex: 'brandGuideUrl', render: (v: string) => v || '—' },
                      {
                        title: 'Action',
                        render: (_: unknown, r: WalletRow) => (
                          <Button size="small" icon={<EditOutlined />} onClick={() => openBilling(r)}>
                            Edit Branding
                          </Button>
                        ),
                      },
                    ]}
                  />
                </Space>
              ),
            },
            {
              key: 'ledger',
              label: 'Ledger & Audit Log',
              children: (
                <Space orientation="vertical" size="large" style={{ width: '100%' }}>
                  <Card size="small" title="Wallet Transaction Ledger">
                    <Table
                      rowKey="id"
                      size="small"
                      dataSource={txs}
                      scroll={{ x: true }}
                      columns={[
                        { title: 'Admin ID', dataIndex: 'adminId' },
                        { title: 'Type', dataIndex: 'type' },
                        { title: 'Amount', dataIndex: 'amount', render: (v: number) => <Tag color={v >= 0 ? 'green' : 'red'}>{v}</Tag> },
                        { title: 'Balance After', dataIndex: 'balanceAfter' },
                        { title: 'Client', dataIndex: 'clientEmail' },
                        { title: 'Note', dataIndex: 'note' },
                        { title: 'Time', dataIndex: 'createdAt', render: (v: number) => new Date(v).toLocaleString() },
                      ]}
                    />
                  </Card>

                  <Card
                    size="small"
                    title="Reseller Audit Log (Telegram Bot Dependent)"
                    extra={
                      <Button icon={<SendOutlined />} disabled={!auditActive} onClick={sendAuditNow}>
                        Send Log File to Telegram
                      </Button>
                    }
                  >
                    <Alert
                      type={auditActive ? 'success' : 'warning'}
                      showIcon
                      style={{ marginBottom: 12 }}
                      title={auditActive ? 'Audit Log is ACTIVE (Telegram bot configured)' : 'Audit Log is DISABLED'}
                      description={
                        auditActive
                          ? 'Reseller actions are logged and delivered to your Telegram bot.'
                          : 'Configure a Telegram Bot Token & Admin Chat ID in Settings → Auto Backup (Telegram) to enable audit logging.'
                      }
                    />
                    <Table
                      rowKey="id"
                      size="small"
                      dataSource={auditLogs}
                      scroll={{ x: true }}
                      columns={[
                        { title: 'Admin', dataIndex: 'adminUsername' },
                        { title: 'Action', dataIndex: 'action' },
                        { title: 'Target', dataIndex: 'target' },
                        { title: 'Details', dataIndex: 'details' },
                        { title: 'Sent', dataIndex: 'sentAt', render: (v: number) => (v > 0 ? <Tag color="green">Sent</Tag> : <Tag>Pending</Tag>) },
                        { title: 'Time', dataIndex: 'createdAt', render: (v: number) => new Date(v).toLocaleString() },
                      ]}
                    />
                  </Card>
                </Space>
              ),
            },
          ]}
        />
      </Card>

      <Modal
        open={Boolean(adjustTarget)}
        title={`Adjust Wallet — ${adjustTarget?.username || ''}`}
        onOk={submitAdjust}
        onCancel={() => setAdjustTarget(null)}
      >
        <Form layout="vertical">
          <Form.Item label="Amount (positive = top-up, negative = deduct)">
            <InputNumber style={{ width: '100%' }} value={adjustAmount} onChange={(v) => setAdjustAmount(Number(v || 0))} />
          </Form.Item>
          <Form.Item label="Note">
            <Input value={adjustNote} onChange={(e) => setAdjustNote(e.target.value)} placeholder="e.g. Bank transfer #123" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={Boolean(billingTarget)}
        title={`Billing & Branding — ${billingTarget?.username || ''}`}
        onOk={submitBilling}
        onCancel={() => setBillingTarget(null)}
      >
        <Form layout="vertical">
          <Form.Item label="Enable Wallet Billing for this Admin">
            <Switch checked={billingWalletEnabled} onChange={setBillingWalletEnabled} />
          </Form.Item>
          <Form.Item label="Currency">
            <Input value={billingCurrency} onChange={(e) => setBillingCurrency(e.target.value)} placeholder="IRT" />
          </Form.Item>
          <Form.Item label="Account Expiry">
            <Space wrap>
              <Button size="small" onClick={() => setBillingExpireAt(Date.now() + 30 * 86400000)}>+30 Days</Button>
              <Button size="small" onClick={() => setBillingExpireAt(Date.now() + 90 * 86400000)}>+90 Days</Button>
              <Button size="small" onClick={() => setBillingExpireAt(0)}>Unlimited</Button>
              <Typography.Text type="secondary">
                {billingExpireAt > 0 ? new Date(billingExpireAt).toLocaleDateString() : 'Unlimited'}
              </Typography.Text>
            </Space>
          </Form.Item>
          <Form.Item label="Custom Brand Title (shown on Sub Page)">
            <Input value={billingTitle} onChange={(e) => setBillingTitle(e.target.value)} placeholder="My VPN Brand" />
          </Form.Item>
          <Form.Item label="Support URL">
            <Input value={billingSupport} onChange={(e) => setBillingSupport(e.target.value)} placeholder="https://t.me/my_support" />
          </Form.Item>
          <Form.Item label="Brand Logo URL">
            <Input value={billingLogo} onChange={(e) => setBillingLogo(e.target.value)} placeholder="https://example.com/logo.png" />
          </Form.Item>
          <Form.Item label="Connection Guide URL">
            <Input value={billingGuide} onChange={(e) => setBillingGuide(e.target.value)} placeholder="https://example.com/guide" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={Boolean(pricingTarget)}
        title={`Role Pricing — ${pricingTarget?.name || ''}`}
        onOk={submitPricing}
        onCancel={() => setPricingTarget(null)}
      >
        <Form layout="vertical">
          <Form.Item label="Price per GB">
            <InputNumber min={0} style={{ width: '100%' }} value={pricePerGb} onChange={(v) => setPricePerGb(Number(v || 0))} />
          </Form.Item>
          <Form.Item label="Price per Account (base fee)">
            <InputNumber min={0} style={{ width: '100%' }} value={pricePerAccount} onChange={(v) => setPricePerAccount(Number(v || 0))} />
          </Form.Item>
          <Form.Item label="Currency">
            <Input value={pricingCurrency} onChange={(e) => setPricingCurrency(e.target.value)} placeholder="IRT" />
          </Form.Item>
        </Form>
      </Modal>
    </ConfigProvider>
  );
}
