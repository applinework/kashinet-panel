import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Form,
  Input,
  Modal,
  Popconfirm,
  Space,
  Switch,
  Table,
  Tag,
  Upload,
  message,
} from 'antd';
import {
  DeleteOutlined,
  EditOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  StopOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { HttpUtil } from '@/utils';

interface OpenVpnOutboundRow {
  id: number;
  tag: string;
  remark: string;
  enabled: boolean;
  configOvpn: string;
  username: string;
  hasPassword: boolean;
  interfaceName: string;
  tunIp: string;
  status: string;
  lastError: string;
}

interface ApiMsg<T = unknown> {
  success?: boolean;
  msg?: string;
  obj?: T;
}

interface OpenVpnModalProps {
  open: boolean;
  onClose: () => void;
  onChanged?: () => void;
}

export default function OpenVpnModal({ open, onClose, onChanged }: OpenVpnModalProps) {
  const { i18n } = useTranslation();
  const isFa = (i18n.language || '').toLowerCase().startsWith('fa');
  const L = (fa: string, en: string) => (isFa ? fa : en);
  const [messageApi, messageContextHolder] = message.useMessage();

  const [loading, setLoading] = useState(false);
  const [rows, setRows] = useState<OpenVpnOutboundRow[]>([]);
  const [installed, setInstalled] = useState(true);
  const [actionId, setActionId] = useState<number | null>(null);

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<OpenVpnOutboundRow | null>(null);
  const [saving, setSaving] = useState(false);
  const [tag, setTag] = useState('');
  const [remark, setRemark] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [configOvpn, setConfigOvpn] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');

  const loadList = useCallback(async () => {
    setLoading(true);
    try {
      const res = (await HttpUtil.get('/panel/api/xray/openvpn/list', undefined, {
        silent: true,
      })) as ApiMsg<{ items: OpenVpnOutboundRow[]; binaryInstalled: boolean }>;
      if (res?.success && res.obj) {
        setRows(res.obj.items || []);
        setInstalled(Boolean(res.obj.binaryInstalled));
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (open) {
      void loadList();
    }
  }, [open, loadList]);

  const openAdd = () => {
    setEditing(null);
    setTag('');
    setRemark('');
    setEnabled(true);
    setConfigOvpn('');
    setUsername('');
    setPassword('');
    setFormOpen(true);
  };

  const openEdit = (row: OpenVpnOutboundRow) => {
    setEditing(row);
    setTag(row.tag);
    setRemark(row.remark || '');
    setEnabled(row.enabled);
    setConfigOvpn(row.configOvpn || '');
    setUsername(row.username || '');
    setPassword('');
    setFormOpen(true);
  };

  const submitForm = async () => {
    setSaving(true);
    try {
      const url = editing
        ? `/panel/api/xray/openvpn/update/${editing.id}`
        : '/panel/api/xray/openvpn/add';
      const res = (await HttpUtil.post(
        url,
        { tag: tag.trim(), remark: remark.trim(), enabled, configOvpn, username: username.trim(), password },
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      )) as ApiMsg;
      if (res?.success) {
        messageApi.success(L('پروفایل OpenVPN ذخیره شد', res.msg || 'Saved'));
        setFormOpen(false);
        await loadList();
        onChanged?.();
      } else {
        messageApi.error(res?.msg || L('خطا در ذخیره پروفایل', 'Failed to save'));
      }
    } finally {
      setSaving(false);
    }
  };

  const handleAction = async (id: number, action: 'start' | 'stop' | 'del') => {
    setActionId(id);
    try {
      const res = (await HttpUtil.post(`/panel/api/xray/openvpn/${action}/${id}`, undefined, {
        headers: { 'Content-Type': 'application/json' },
        silent: true,
      })) as ApiMsg;
      if (res?.success) {
        messageApi.success(res.msg || 'Done');
        await loadList();
        onChanged?.();
      } else {
        messageApi.error(res?.msg || L('عملیات ناموفق بود', 'Action failed'));
        await loadList();
      }
    } finally {
      setActionId(null);
    }
  };

  return (
    <>
      {messageContextHolder}
      <Modal
        open={open}
        title={L('مدیریت اوتباند OpenVPN', 'OpenVPN Outbounds')}
        onCancel={onClose}
        footer={null}
        width={900}
      >
        <div dir={isFa ? 'rtl' : 'ltr'}>
          <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
            {!installed && (
              <Alert
                type="warning"
                showIcon
                title={L('بسته openvpn روی سرور نصب نیست', 'OpenVPN binary is not installed')}
                description={L(
                  'برای راه‌اندازی اوتباند OpenVPN روی سرور لینوکس اجرا کنید: apt-get install -y openvpn',
                  'Install it on your Linux server with: apt-get install -y openvpn',
                )}
              />
            )}
            <Alert
              type="info"
              showIcon
              title={L('ایزوله‌سازی کامل ترافیک', 'Isolated Policy-Routed Outbound')}
              description={L(
                'هر فایل .ovpn روی یک اینترفیس tun اختصاصی (با route-nopull) بالا می‌آید و به‌صورت خودکار به‌عنوان اوتباند freedom در Xray ثبت می‌شود تا ترافیک کل سرور بهم نریزد.',
                'Each .ovpn runs on its own isolated tun interface (with route-nopull) and registers as a freedom outbound tag in Xray without hijacking the host default route.',
              )}
            />
            <Space>
              <Button type="primary" icon={<PlusOutlined />} onClick={openAdd}>
                {L('افزودن اوتباند OpenVPN', 'Add OpenVPN Outbound')}
              </Button>
              <Button onClick={loadList} loading={loading}>
                {L('بروزرسانی', 'Refresh')}
              </Button>
            </Space>

            <Table
              rowKey="id"
              size="small"
              loading={loading}
              dataSource={rows}
              scroll={{ x: true }}
              columns={[
                { title: L('تگ اوتباند', 'Tag'), dataIndex: 'tag' },
                { title: L('توضیح', 'Remark'), dataIndex: 'remark', render: (v: string) => v || '—' },
                { title: L('اینترفیس', 'Interface'), dataIndex: 'interfaceName', render: (v: string) => v || '—' },
                { title: 'Tun IP', dataIndex: 'tunIp', render: (v: string) => v || '—' },
                {
                  title: L('وضعیت', 'Status'),
                  dataIndex: 'status',
                  render: (v: string, r: OpenVpnOutboundRow) => (
                    <Tag color={v === 'running' ? 'green' : v === 'error' ? 'red' : 'default'} title={r.lastError || ''}>
                      {v}
                    </Tag>
                  ),
                },
                {
                  title: L('عملیات', 'Actions'),
                  render: (_: unknown, r: OpenVpnOutboundRow) => (
                    <Space size="small">
                      {r.status !== 'running' ? (
                        <Button
                          size="small"
                          type="primary"
                          icon={<PlayCircleOutlined />}
                          loading={actionId === r.id}
                          onClick={() => handleAction(r.id, 'start')}
                        >
                          {L('شروع', 'Start')}
                        </Button>
                      ) : (
                        <Button
                          size="small"
                          danger
                          icon={<StopOutlined />}
                          loading={actionId === r.id}
                          onClick={() => handleAction(r.id, 'stop')}
                        >
                          {L('توقف', 'Stop')}
                        </Button>
                      )}
                      <Button size="small" icon={<EditOutlined />} onClick={() => openEdit(r)} />
                      <Popconfirm
                        title={L('حذف این اوتباند OpenVPN؟', 'Delete this OpenVPN outbound?')}
                        onConfirm={() => handleAction(r.id, 'del')}
                      >
                        <Button size="small" danger icon={<DeleteOutlined />} />
                      </Popconfirm>
                    </Space>
                  ),
                },
              ]}
            />
          </Space>
        </div>
      </Modal>

      <Modal
        open={formOpen}
        title={editing ? L('ویرایش اوتباند OpenVPN', 'Edit OpenVPN Outbound') : L('افزودن اوتباند OpenVPN', 'Add OpenVPN Outbound')}
        okText={L('ذخیره', 'Save')}
        cancelText={L('انصراف', 'Cancel')}
        confirmLoading={saving}
        onOk={submitForm}
        onCancel={() => setFormOpen(false)}
        width={680}
      >
        <div dir={isFa ? 'rtl' : 'ltr'}>
          <Form layout="vertical">
            <Form.Item label={L('تگ اوتباند (برای استفاده در روتینگ)', 'Outbound Tag (used in Routing)')} required>
              <Input value={tag} onChange={(e) => setTag(e.target.value)} placeholder="ovpn-de" />
            </Form.Item>
            <Form.Item label={L('توضیح (اختیاری)', 'Remark (optional)')}>
              <Input value={remark} onChange={(e) => setRemark(e.target.value)} placeholder="Germany OpenVPN" />
            </Form.Item>
            <Form.Item label={L('فایل یا متن کانفیگ (.ovpn)', 'OpenVPN Config (.ovpn)')} required>
              <Upload
                accept=".ovpn,.conf,.txt"
                showUploadList={false}
                beforeUpload={(file) => {
                  const reader = new FileReader();
                  reader.onload = () => setConfigOvpn(String(reader.result || ''));
                  reader.readAsText(file);
                  return false;
                }}
              >
                <Button icon={<UploadOutlined />} style={{ marginBottom: 8 }}>
                  {L('آپلود فایل .ovpn', 'Upload .ovpn file')}
                </Button>
              </Upload>
              <Input.TextArea
                rows={7}
                value={configOvpn}
                onChange={(e) => setConfigOvpn(e.target.value)}
                placeholder="client&#10;proto udp&#10;remote vpn.example.com 1194&#10;..."
              />
            </Form.Item>
            <Space style={{ width: '100%' }} wrap>
              <Form.Item label={L('نام کاربری (اختیاری)', 'Username (optional)')}>
                <Input value={username} onChange={(e) => setUsername(e.target.value)} />
              </Form.Item>
              <Form.Item label={L('رمز عبور (اختیاری)', 'Password (optional)')}>
                <Input.Password
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={editing?.hasPassword ? '•••••••• (saved)' : ''}
                />
              </Form.Item>
              <Form.Item label={L('اجرای خودکار', 'Auto-start')}>
                <Switch checked={enabled} onChange={setEnabled} />
              </Form.Item>
            </Space>
          </Form>
        </div>
      </Modal>
    </>
  );
}
