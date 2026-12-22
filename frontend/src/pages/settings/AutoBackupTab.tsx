import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  CloudUploadOutlined,
  DeleteOutlined,
  SaveOutlined,
  SendOutlined,
} from '@ant-design/icons';
import { HttpUtil } from '@/utils';

interface AutoBackupConfigView {
  enabled: boolean;
  hasBotToken: boolean;
  botTokenMasked: string;
  chatId: string;
  intervalHours: number;
  lastRunAt: number;
  lastStatus: string;
  lastError: string;
}

interface AutoBackupRunResult {
  sentAt: number;
  chatIds: string[];
  summary: {
    adminsCount: number;
    clientsCount: number;
    inboundsCount: number;
    fullSize: number;
    standardSize: number;
  };
  fullFile: string;
  stdFile: string;
}

interface ApiMsg<T = unknown> {
  success?: boolean;
  msg?: string;
  obj?: T;
}

const PRESET_HOURS = [1, 3, 6, 12, 24];

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export default function AutoBackupTab() {
  const { i18n } = useTranslation();
  const isFa = (i18n.language || '').toLowerCase().startsWith('fa');
  const L = (fa: string, en: string) => (isFa ? fa : en);
  const [messageApi, messageContextHolder] = message.useMessage();
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [runningNow, setRunningNow] = useState(false);

  const [enabled, setEnabled] = useState(false);
  const [hasBotToken, setHasBotToken] = useState(false);
  const [botTokenMasked, setBotTokenMasked] = useState('');
  const [botToken, setBotToken] = useState('');
  const [clearBotToken, setClearBotToken] = useState(false);
  const [chatId, setChatId] = useState('');
  const [intervalHours, setIntervalHours] = useState(6);
  const [lastRunAt, setLastRunAt] = useState(0);
  const [lastStatus, setLastStatus] = useState('');
  const [lastError, setLastError] = useState('');

  const applyView = useCallback((v: AutoBackupConfigView | null | undefined) => {
    if (!v) return;
    setEnabled(Boolean(v.enabled));
    setHasBotToken(Boolean(v.hasBotToken));
    setBotTokenMasked(v.botTokenMasked || '');
    setChatId(v.chatId || '');
    setIntervalHours(v.intervalHours >= 1 ? v.intervalHours : 6);
    setLastRunAt(v.lastRunAt || 0);
    setLastStatus(v.lastStatus || '');
    setLastError(v.lastError || '');
    setBotToken('');
    setClearBotToken(false);
  }, []);

  const loadConfig = useCallback(async () => {
    setLoading(true);
    try {
      const msg = (await HttpUtil.get('/panel/api/setting/autoBackup', undefined, {
        silent: true,
      })) as ApiMsg<AutoBackupConfigView>;
      if (msg?.success && msg.obj) {
        applyView(msg.obj);
      } else if (msg?.msg) {
        messageApi.error(msg.msg);
      }
    } finally {
      setLoading(false);
    }
  }, [applyView, messageApi]);

  useEffect(() => {
    void loadConfig();
  }, [loadConfig]);

  async function onSave() {
    setSaving(true);
    try {
      const msg = (await HttpUtil.post(
        '/panel/api/setting/autoBackup',
        {
          enabled,
          botToken: botToken.trim(),
          clearBotToken,
          chatId: chatId.trim(),
          intervalHours,
        },
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      )) as ApiMsg<AutoBackupConfigView>;
      if (msg?.success && msg.obj) {
        applyView(msg.obj);
        messageApi.success(msg.msg || 'Auto backup settings saved');
      } else {
        messageApi.error(msg?.msg || 'Failed to save auto backup settings');
      }
    } finally {
      setSaving(false);
    }
  }

  async function onSendNow() {
    setRunningNow(true);
    try {
      const msg = (await HttpUtil.post(
        '/panel/api/setting/autoBackup/runNow',
        undefined,
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      )) as ApiMsg<AutoBackupRunResult>;
      if (msg?.success && msg.obj) {
        const s = msg.obj.summary;
        messageApi.success(
          `Sent 2 backups: Full (${formatBytes(s.fullSize)}) & Standard 3x-ui (${formatBytes(s.standardSize)})`,
        );
        await loadConfig();
      } else {
        messageApi.error(msg?.msg || 'Failed to send backups to Telegram');
        await loadConfig();
      }
    } finally {
      setRunningNow(false);
    }
  }

  return (
    <>
      {messageContextHolder}
      <Spin spinning={loading}>
        <Space orientation="vertical" size="large" style={{ width: '100%' }}>
          <Alert
            type="info"
            showIcon
            icon={<CloudUploadOutlined />}
            title={L('بکاپر خودکار دوگانه تلگرام', 'Automatic Dual Telegram Backupper')}
            description={L(
              'در هر چرخه به‌صورت خودکار ۲ فایل بکاپ سالم SQLite ساخته و به ربات تلگرام ارسال می‌شود: (۱) بکاپ کامل KashiNet (همه ادمین‌ها، رول‌ها، نمایندگان، کاربران و اینباندها) و (۲) بکاپ سازگار با پنل عادی 3x-ui / x-ui.',
              'Every scheduled cycle automatically creates and verifies 2 healthy SQLite backup files and sends both to your Telegram bot: (1) Full KashiNet Backup (all admins, roles, resellers, users, inbounds & nodes) and (2) Standard 3x-ui / x-ui Compatible Backup (primary owner + all users & inbounds).',
            )}
          />

          <Form layout="vertical" style={{ maxWidth: 620 }}>
            <Form.Item label={L('فعال‌سازی بکاپ خودکار', 'Enable Automatic Backup')}>
              <Switch
                checked={enabled}
                onChange={setEnabled}
                checkedChildren="ON"
                unCheckedChildren="OFF"
              />
            </Form.Item>

            <Form.Item
              label={
                <Space>
                  <span>Telegram Bot Token</span>
                  {hasBotToken && !clearBotToken && (
                    <Tag color="green">Saved: {botTokenMasked}</Tag>
                  )}
                  {clearBotToken && <Tag color="red">Will be cleared on save</Tag>}
                </Space>
              }
              extra="Create a bot with @BotFather and paste its token here. Leave blank to keep the saved token."
            >
              <Space.Compact style={{ width: '100%' }}>
                <Input.Password
                  value={botToken}
                  onChange={(e) => {
                    setBotToken(e.target.value);
                    if (e.target.value) setClearBotToken(false);
                  }}
                  placeholder={hasBotToken ? '•••••••••••••••• (leave blank to keep)' : '123456789:AAH...'}
                  autoComplete="off"
                />
                {hasBotToken && (
                  <Button
                    danger
                    icon={<DeleteOutlined />}
                    onClick={() => {
                      setBotToken('');
                      setClearBotToken(true);
                    }}
                  >
                    Clear
                  </Button>
                )}
              </Space.Compact>
            </Form.Item>

            <Form.Item
              label={L('آیدی عددی ادمین ربات', 'Admin Numeric Chat ID')}
              extra={L(
                'آیدی عددی تلگرام شما (مثلاً 123456789). می‌توانید چند آیدی را با کاما جدا کنید (شامل کانال/گروه -100...).',
                'Your Telegram numeric ID (e.g. 123456789). You can enter multiple IDs separated by commas, including channel/group IDs (-100...).',
              )}
            >
              <Input
                value={chatId}
                onChange={(e) => setChatId(e.target.value)}
                placeholder="123456789"
              />
            </Form.Item>

            <Form.Item label={L('بازه زمانی بکاپ (ساعت)', 'Backup Interval (Hours)')}>
              <Space wrap>
                <InputNumber
                  min={1}
                  max={720}
                  value={intervalHours}
                  onChange={(v) => setIntervalHours(typeof v === 'number' && v >= 1 ? v : 1)}
                  addonAfter="hours"
                />
                {PRESET_HOURS.map((h) => (
                  <Button
                    key={h}
                    size="small"
                    type={intervalHours === h ? 'primary' : 'default'}
                    onClick={() => setIntervalHours(h)}
                  >
                    {h}h
                  </Button>
                ))}
              </Space>
            </Form.Item>

            <Space wrap>
              <Button
                type="primary"
                icon={<SaveOutlined />}
                loading={saving}
                onClick={onSave}
              >
                {L('ذخیره تنظیمات بکاپ خودکار', 'Save Auto Backup Settings')}
              </Button>
              <Button
                icon={<SendOutlined />}
                loading={runningNow}
                onClick={onSendNow}
              >
                {L('ارسال هر دو بکاپ همین الان', 'Send Both Backups Now')}
              </Button>
            </Space>
          </Form>

          <Card size="small" title="Last Backup Status">
            <Space orientation="vertical" size="small" style={{ width: '100%' }}>
              <Space>
                <Typography.Text type="secondary">Status:</Typography.Text>
                {lastStatus === 'success' && <Tag color="success">Success</Tag>}
                {lastStatus === 'error' && <Tag color="error">Failed</Tag>}
                {!lastStatus && <Tag>Never run</Tag>}
              </Space>
              <Space>
                <Typography.Text type="secondary">Last Run:</Typography.Text>
                <Typography.Text>
                  {lastRunAt > 0 ? new Date(lastRunAt * 1000).toLocaleString() : '—'}
                </Typography.Text>
              </Space>
              {lastError && (
                <Alert type="error" showIcon title={lastError} />
              )}
            </Space>
          </Card>
        </Space>
      </Spin>
    </>
  );
}
