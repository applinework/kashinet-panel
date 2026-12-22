import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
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
  const { i18n } = useTranslation();
  const isFa = (i18n.language || '').toLowerCase().startsWith('fa');
  const L = (fa: string, en: string) => (isFa ? fa : en);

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
      messageApi.success(L('کیف پول با موفقیت به‌روزرسانی شد', res.msg || 'Wallet updated'));
      setAdjustTarget(null);
      setAdjustAmount(0);
      setAdjustNote('');
      void loadAll();
    } else {
      messageApi.error(res?.msg || L('خطا در به‌روزرسانی کیف پول', 'Failed to update wallet'));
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
      messageApi.success(L('تنظیمات با موفقیت ذخیره شد', res.msg || 'Saved'));
      setBillingTarget(null);
      void loadAll();
    } else {
      messageApi.error(res?.msg || L('خطا در ذخیره تنظیمات', 'Failed to save'));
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
      messageApi.success(L('تعرفه رول ذخیره شد', res.msg || 'Role pricing saved'));
      setPricingTarget(null);
      void loadAll();
    } else {
      messageApi.error(res?.msg || L('خطا در ذخیره تعرفه', 'Failed to save pricing'));
    }
  };

  const sendAuditNow = async () => {
    const res = (await HttpUtil.post('/panel/api/finance/auditLogs/sendNow', undefined, {
      headers: { 'Content-Type': 'application/json' },
      silent: true,
    })) as ApiMsg<{ sent: number }>;
    if (res?.success) {
      messageApi.success(
        L(
          `${res.obj?.sent ?? 0} رکورد لاگ به ربات تلگرام ارسال شد`,
          `Sent ${res.obj?.sent ?? 0} audit log entries to Telegram`,
        ),
      );
      void loadAll();
    } else {
      messageApi.error(res?.msg || L('ارسال فایل لاگ ناموفق بود', 'Failed to send audit logs'));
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
        <div dir={isFa ? 'rtl' : 'ltr'}>
          <Space orientation="vertical" size="large" style={{ width: '100%' }}>
            <Card title={<Space><WalletOutlined /> {L('کیف پول من', 'My Reseller Wallet')}</Space>} loading={loading}>
              <Space size="large" wrap>
                <div>
                  <Typography.Text type="secondary">{L('موجودی', 'Balance')}</Typography.Text>
                  <Typography.Title level={3} style={{ margin: 0 }}>
                    {myWallet ? `${myWallet.walletBalance.toLocaleString()} ${myWallet.currency}` : '—'}
                  </Typography.Title>
                </div>
                <div>
                  <Typography.Text type="secondary">{L('وضعیت کیف پول', 'Wallet Billing')}</Typography.Text>
                  <div>{myWallet?.walletEnabled ? <Tag color="green">{L('فعال', 'Active')}</Tag> : <Tag>{L('غیرفعال', 'Disabled')}</Tag>}</div>
                </div>
                <div>
                  <Typography.Text type="secondary">{L('تاریخ انقضا', 'Account Expiry')}</Typography.Text>
                  <div>
                    {myWallet && myWallet.expireAt > 0
                      ? new Date(myWallet.expireAt).toLocaleDateString(isFa ? 'fa-IR' : undefined)
                      : L('نامحدود', 'Unlimited')}
                  </div>
                </div>
              </Space>
            </Card>
            <Card title={L('تاریخچه تراکنش‌های من', 'My Transaction Ledger')}>
              <Table
                rowKey="id"
                dataSource={txs}
                size="small"
                columns={[
                  { title: L('نوع', 'Type'), dataIndex: 'type' },
                  { title: L('مبلغ', 'Amount'), dataIndex: 'amount', render: (v: number) => <Tag color={v >= 0 ? 'green' : 'red'}>{v}</Tag> },
                  { title: L('موجودی بعد', 'Balance After'), dataIndex: 'balanceAfter' },
                  { title: L('کاربر', 'Client'), dataIndex: 'clientEmail' },
                  { title: L('توضیح', 'Note'), dataIndex: 'note' },
                  { title: L('زمان', 'Time'), dataIndex: 'createdAt', render: (v: number) => new Date(v).toLocaleString(isFa ? 'fa-IR' : undefined) },
                ]}
              />
            </Card>
          </Space>
        </div>
      </ConfigProvider>
    );
  }

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <div dir={isFa ? 'rtl' : 'ltr'}>
        <Card
          title={<Space><DollarOutlined /> {L('مالی، کیف پول و برندینگ نمایندگان', 'Finance, Billing & White-Label Suite')}</Space>}
          extra={<Button onClick={loadAll} loading={loading}>{L('بروزرسانی', 'Refresh')}</Button>}
        >
          <Tabs
            items={[
              {
                key: 'wallets',
                label: L('کیف پول و انقضای نمایندگان', 'Wallets & Expiry'),
                children: (
                  <Table
                    rowKey="id"
                    loading={loading}
                    dataSource={wallets}
                    scroll={{ x: true }}
                    columns={[
                      { title: L('ادمین / نماینده', 'Admin'), dataIndex: 'username' },
                      { title: L('نقش', 'Role'), dataIndex: 'roleName' },
                      {
                        title: L('کیف پول', 'Wallet'),
                        dataIndex: 'walletEnabled',
                        render: (v: boolean) => (v ? <Tag color="green">{L('فعال', 'Enabled')}</Tag> : <Tag>{L('خاموش', 'Off')}</Tag>),
                      },
                      {
                        title: L('موجودی', 'Balance'),
                        render: (_: unknown, r: WalletRow) => `${r.walletBalance.toLocaleString()} ${r.currency}`,
                      },
                      {
                        title: L('تاریخ انقضا', 'Expiry'),
                        dataIndex: 'expireAt',
                        render: (v: number) =>
                          v > 0 ? (
                            <Tag color={v <= Date.now() ? 'red' : 'blue'}>
                              {new Date(v).toLocaleDateString(isFa ? 'fa-IR' : undefined)}
                            </Tag>
                          ) : (
                            <Tag>{L('نامحدود', 'Unlimited')}</Tag>
                          ),
                      },
                      {
                        title: L('عملیات', 'Actions'),
                        render: (_: unknown, r: WalletRow) => (
                          <Space>
                            <Button size="small" type="primary" onClick={() => { setAdjustTarget(r); setAdjustAmount(0); setAdjustNote(''); }}>
                              {L('شارژ / کسر اعتبار', 'Top-up / Adjust')}
                            </Button>
                            <Button size="small" icon={<EditOutlined />} onClick={() => openBilling(r)}>
                              {L('تنظیمات', 'Settings')}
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
                label: L('تعرفه رول‌ها', 'Role Pricing'),
                children: (
                  <Table
                    rowKey="id"
                    loading={loading}
                    dataSource={roles}
                    columns={[
                      { title: L('نقش', 'Role'), dataIndex: 'name' },
                      { title: L('قیمت هر GB', 'Price / GB'), dataIndex: 'pricePerGb' },
                      { title: L('قیمت هر اکانت', 'Price / Account'), dataIndex: 'pricePerAccount' },
                      { title: L('واحد پول', 'Currency'), dataIndex: 'currency' },
                      {
                        title: L('عملیات', 'Action'),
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
                            {L('ویرایش تعرفه', 'Edit Pricing')}
                          </Button>
                        ),
                      },
                    ]}
                  />
                ),
              },
              {
                key: 'branding',
                label: L('برندینگ ساب (White-Label)', 'White-Label Sub'),
                children: (
                  <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                    <Alert
                      type="info"
                      showIcon
                      title={L('برندینگ اختصاصی و امن', 'Privacy-Safe White-Label Branding')}
                      description={L(
                        'فقط نام برند، لوگو، لینک پشتیبانی و لینک آموزش که خود نماینده تنظیم کرده روی صفحه ساب نمایش داده می‌شود. یوزرنیم نماینده هرگز نمایش داده نمی‌شود.',
                        "Only explicitly configured Brand Title, Logo URL, Support URL, and Guide URL are shown on a reseller's subscription page. Reseller usernames are NEVER exposed.",
                      )}
                    />
                    <Table
                      rowKey="id"
                      loading={loading}
                      dataSource={wallets}
                      scroll={{ x: true }}
                      columns={[
                        { title: L('ادمین / نماینده', 'Admin'), dataIndex: 'username' },
                        { title: L('نام برند', 'Brand Title'), dataIndex: 'profileTitle', render: (v: string) => v || '—' },
                        { title: L('لینک پشتیبانی', 'Support URL'), dataIndex: 'supportUrl', render: (v: string) => v || '—' },
                        { title: L('لینک لوگو', 'Logo URL'), dataIndex: 'brandLogoUrl', render: (v: string) => v || '—' },
                        { title: L('لینک آموزش', 'Guide URL'), dataIndex: 'brandGuideUrl', render: (v: string) => v || '—' },
                        {
                          title: L('عملیات', 'Action'),
                          render: (_: unknown, r: WalletRow) => (
                            <Button size="small" icon={<EditOutlined />} onClick={() => openBilling(r)}>
                              {L('ویرایش برندینگ', 'Edit Branding')}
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
                label: L('تراکنش‌ها و لاگ اقدامات', 'Ledger & Audit Log'),
                children: (
                  <Space orientation="vertical" size="large" style={{ width: '100%' }}>
                    <Card size="small" title={L('دفتر کل تراکنش‌های کیف پول', 'Wallet Transaction Ledger')}>
                      <Table
                        rowKey="id"
                        size="small"
                        dataSource={txs}
                        scroll={{ x: true }}
                        columns={[
                          { title: L('آیدی ادمین', 'Admin ID'), dataIndex: 'adminId' },
                          { title: L('نوع', 'Type'), dataIndex: 'type' },
                          { title: L('مبلغ', 'Amount'), dataIndex: 'amount', render: (v: number) => <Tag color={v >= 0 ? 'green' : 'red'}>{v}</Tag> },
                          { title: L('موجودی بعد', 'Balance After'), dataIndex: 'balanceAfter' },
                          { title: L('کاربر', 'Client'), dataIndex: 'clientEmail' },
                          { title: L('توضیح', 'Note'), dataIndex: 'note' },
                          { title: L('زمان', 'Time'), dataIndex: 'createdAt', render: (v: number) => new Date(v).toLocaleString(isFa ? 'fa-IR' : undefined) },
                        ]}
                      />
                    </Card>

                    <Card
                      size="small"
                      title={L('لاگ اقدامات نمایندگان (وابسته به ربات تلگرام)', 'Reseller Audit Log (Telegram Bot Dependent)')}
                      extra={
                        <Button icon={<SendOutlined />} disabled={!auditActive} onClick={sendAuditNow}>
                          {L('ارسال فایل لاگ به تلگرام', 'Send Log File to Telegram')}
                        </Button>
                      }
                    >
                      <Alert
                        type={auditActive ? 'success' : 'warning'}
                        showIcon
                        style={{ marginBottom: 12 }}
                        title={
                          auditActive
                            ? L('لاگ اقدامات فعال است (ربات تلگرام متصل)', 'Audit Log is ACTIVE (Telegram bot configured)')
                            : L('لاگ اقدامات غیرفعال است', 'Audit Log is DISABLED')
                        }
                        description={
                          auditActive
                            ? L('اقدامات نمایندگان ثبت و به ربات تلگرام ارسال می‌شوند.', 'Reseller actions are logged and delivered to your Telegram bot.')
                            : L(
                                'برای فعال‌سازی، توکن ربات تلگرام و آیدی عددی ادمین را در بخش Settings → بکاپ خودکار تلگرام ثبت کنید.',
                                'Configure a Telegram Bot Token & Admin Chat ID in Settings → Auto Backup (Telegram) to enable audit logging.',
                              )
                        }
                      />
                      <Table
                        rowKey="id"
                        size="small"
                        dataSource={auditLogs}
                        scroll={{ x: true }}
                        columns={[
                          { title: L('ادمین', 'Admin'), dataIndex: 'adminUsername' },
                          { title: L('عملیات', 'Action'), dataIndex: 'action' },
                          { title: L('هدف', 'Target'), dataIndex: 'target' },
                          { title: L('جزئیات', 'Details'), dataIndex: 'details' },
                          {
                            title: L('ارسال', 'Sent'),
                            dataIndex: 'sentAt',
                            render: (v: number) => (v > 0 ? <Tag color="green">{L('ارسال شد', 'Sent')}</Tag> : <Tag>{L('در انتظار', 'Pending')}</Tag>),
                          },
                          { title: L('زمان', 'Time'), dataIndex: 'createdAt', render: (v: number) => new Date(v).toLocaleString(isFa ? 'fa-IR' : undefined) },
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
          title={L(`شارژ / کسر کیف پول — ${adjustTarget?.username || ''}`, `Adjust Wallet — ${adjustTarget?.username || ''}`)}
          okText={L('ثبت', 'Save')}
          cancelText={L('انصراف', 'Cancel')}
          onOk={submitAdjust}
          onCancel={() => setAdjustTarget(null)}
        >
          <Form layout="vertical">
            <Form.Item label={L('مبلغ (مثبت = شارژ، منفی = کسر)', 'Amount (positive = top-up, negative = deduct)')}>
              <InputNumber style={{ width: '100%' }} value={adjustAmount} onChange={(v) => setAdjustAmount(Number(v || 0))} />
            </Form.Item>
            <Form.Item label={L('توضیح', 'Note')}>
              <Input value={adjustNote} onChange={(e) => setAdjustNote(e.target.value)} placeholder={L('مثلاً: کارت‌به‌کارت #123', 'e.g. Bank transfer #123')} />
            </Form.Item>
          </Form>
        </Modal>

        <Modal
          open={Boolean(billingTarget)}
          title={L(`تنظیمات مالی و برندینگ — ${billingTarget?.username || ''}`, `Billing & Branding — ${billingTarget?.username || ''}`)}
          okText={L('ذخیره', 'Save')}
          cancelText={L('انصراف', 'Cancel')}
          onOk={submitBilling}
          onCancel={() => setBillingTarget(null)}
        >
          <Form layout="vertical">
            <Form.Item label={L('فعال‌سازی کیف پول برای این نماینده', 'Enable Wallet Billing for this Admin')}>
              <Switch checked={billingWalletEnabled} onChange={setBillingWalletEnabled} />
            </Form.Item>
            <Form.Item label={L('واحد پول', 'Currency')}>
              <Input value={billingCurrency} onChange={(e) => setBillingCurrency(e.target.value)} placeholder="IRT" />
            </Form.Item>
            <Form.Item label={L('تاریخ انقضای نماینده', 'Account Expiry')}>
              <Space wrap>
                <Button size="small" onClick={() => setBillingExpireAt(Date.now() + 30 * 86400000)}>{L('+۳۰ روز', '+30 Days')}</Button>
                <Button size="small" onClick={() => setBillingExpireAt(Date.now() + 90 * 86400000)}>{L('+۹۰ روز', '+90 Days')}</Button>
                <Button size="small" onClick={() => setBillingExpireAt(0)}>{L('نامحدود', 'Unlimited')}</Button>
                <Typography.Text type="secondary">
                  {billingExpireAt > 0 ? new Date(billingExpireAt).toLocaleDateString(isFa ? 'fa-IR' : undefined) : L('نامحدود', 'Unlimited')}
                </Typography.Text>
              </Space>
            </Form.Item>
            <Form.Item label={L('نام برند اختصاصی (روی صفحه ساب)', 'Custom Brand Title (shown on Sub Page)')}>
              <Input value={billingTitle} onChange={(e) => setBillingTitle(e.target.value)} placeholder="My VPN Brand" />
            </Form.Item>
            <Form.Item label={L('لینک پشتیبانی', 'Support URL')}>
              <Input value={billingSupport} onChange={(e) => setBillingSupport(e.target.value)} placeholder="https://t.me/my_support" />
            </Form.Item>
            <Form.Item label={L('لینک لوگو', 'Brand Logo URL')}>
              <Input value={billingLogo} onChange={(e) => setBillingLogo(e.target.value)} placeholder="https://example.com/logo.png" />
            </Form.Item>
            <Form.Item label={L('لینک آموزش اتصال', 'Connection Guide URL')}>
              <Input value={billingGuide} onChange={(e) => setBillingGuide(e.target.value)} placeholder="https://example.com/guide" />
            </Form.Item>
          </Form>
        </Modal>

        <Modal
          open={Boolean(pricingTarget)}
          title={L(`تعرفه رول — ${pricingTarget?.name || ''}`, `Role Pricing — ${pricingTarget?.name || ''}`)}
          okText={L('ذخیره', 'Save')}
          cancelText={L('انصراف', 'Cancel')}
          onOk={submitPricing}
          onCancel={() => setPricingTarget(null)}
        >
          <Form layout="vertical">
            <Form.Item label={L('قیمت هر گیگابایت (GB)', 'Price per GB')}>
              <InputNumber min={0} style={{ width: '100%' }} value={pricePerGb} onChange={(v) => setPricePerGb(Number(v || 0))} />
            </Form.Item>
            <Form.Item label={L('قیمت پایه هر اکانت', 'Price per Account (base fee)')}>
              <InputNumber min={0} style={{ width: '100%' }} value={pricePerAccount} onChange={(v) => setPricePerAccount(Number(v || 0))} />
            </Form.Item>
            <Form.Item label={L('واحد پول', 'Currency')}>
              <Input value={pricingCurrency} onChange={(e) => setPricingCurrency(e.target.value)} placeholder="IRT" />
            </Form.Item>
          </Form>
        </Modal>
      </div>
    </ConfigProvider>
  );
}
