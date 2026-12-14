import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormContext, useWatch } from 'react-hook-form';
import { Button, Card, Col, Form, Input, InputNumber, Row, Segmented, Select, Space, Switch } from 'antd';
import { CopyOutlined, DeleteOutlined, PlusOutlined } from '@ant-design/icons';

import {
  createSubscriptionProfileDraft,
  duplicateSubscriptionProfile,
  normalizeSubscriptionPort,
  planDefaultSubscriptionPortSync,
  type DefaultSubscriptionPortSyncState,
} from '@/lib/xray/subscription-profile';

import SubscriptionProfileEditor from './subscription-profile-editor';
import './external-proxy.css';

const FORCE_TLS_OPTIONS = [
  { label: 'Same', value: 'same' },
  { label: 'TLS', value: 'tls' },
  { label: 'None', value: 'none' },
];

export default function ExternalProxyForm() {
  const { t } = useTranslation();
  const form = Form.useFormInstance();
  const { control, setValue: setRHFValue } = useFormContext();
  const [editorMode, setEditorMode] = useState<'simple' | 'advanced'>('simple');
  const watchedParentPort = useWatch({ control, name: 'port' });
  const parentNetwork = (useWatch({ control, name: 'streamSettings.network' }) ?? 'tcp') as string;
  const parentSecurity = (useWatch({ control, name: 'streamSettings.security' }) ?? 'none') as string;
  const watchedProfiles = Form.useWatch(
    ['streamSettings', 'externalProxy'],
    form,
  ) as Array<{ port?: unknown }> | undefined;
  const profilesEnabled = Array.isArray(watchedProfiles) && watchedProfiles.length > 0;
  const watchedDefaultProfilePort = Form.useWatch(
    ['streamSettings', 'externalProxy', 0, 'port'],
    { form, preserve: true },
  );
  const portSyncStateRef = useRef<DefaultSubscriptionPortSyncState | null>(null);

  useEffect(() => {
    if (!profilesEnabled) {
      portSyncStateRef.current = null;
      return;
    }

    const current = {
      inboundPort: normalizeSubscriptionPort(watchedParentPort),
      profilePort: normalizeSubscriptionPort(watchedDefaultProfilePort),
    };
    const plan = planDefaultSubscriptionPortSync(
      portSyncStateRef.current,
      current,
    );

    portSyncStateRef.current = plan.state;

    if (
      plan.setInboundPort !== undefined
      && plan.setInboundPort !== current.inboundPort
    ) {
      form.setFieldValue('port', plan.setInboundPort);
      setRHFValue(
        'port',
        plan.setInboundPort,
        { shouldDirty: true },
      );
    }

    if (
      plan.setProfilePort !== undefined
      && plan.setProfilePort !== current.profilePort
    ) {
      form.setFieldValue(
        ['streamSettings', 'externalProxy', 0, 'port'],
        plan.setProfilePort,
      );
      setRHFValue(
        'streamSettings.externalProxy.0.port',
        plan.setProfilePort,
        { shouldDirty: true },
      );
    }
  }, [
    form,
    setRHFValue,
    watchedDefaultProfilePort,
    watchedParentPort,
    profilesEnabled,
  ]);

  const toggleProfiles = (on: boolean) => {
    const parentPort = normalizeSubscriptionPort(watchedParentPort);
    const profiles = on
      ? [createSubscriptionProfileDraft(parentPort ?? undefined)]
      : [];

    form.setFieldValue(
      ['streamSettings', 'externalProxy'],
      profiles,
    );

    setRHFValue(
      'streamSettings.externalProxy',
      profiles,
      {
        shouldDirty: true,
        shouldTouch: true,
      },
    );
  };

  return (
    <Form.Item
      noStyle
      shouldUpdate={(prev, curr) => {
        const a = (prev.streamSettings as { externalProxy?: unknown[] } | undefined)?.externalProxy;
        const b = (curr.streamSettings as { externalProxy?: unknown[] } | undefined)?.externalProxy;
        return (Array.isArray(a) ? a.length : 0) !== (Array.isArray(b) ? b.length : 0);
      }}
    >
      {({ getFieldValue }) => {
        const profiles = getFieldValue(['streamSettings', 'externalProxy']);
        const enabled = Array.isArray(profiles) && profiles.length > 0;

        return (
          <>
            <Form.Item
              label="External Proxy / Host (3x-ui)"
              extra={t('pages.inbounds.form.subscriptionProfilesHint')}
            >
              <Space>
                <Switch checked={enabled} onChange={toggleProfiles} />
                {enabled && (
                  <Segmented
                    size="small"
                    value={editorMode}
                    onChange={(v) => setEditorMode(v as 'simple' | 'advanced')}
                    options={[
                      { label: 'Simple Host (3x-ui)', value: 'simple' },
                      { label: 'Advanced', value: 'advanced' },
                    ]}
                  />
                )}
              </Space>
            </Form.Item>

            {enabled && (
              <Form.Item wrapperCol={{ span: 24 }}>
                <Form.List name={['streamSettings', 'externalProxy']}>
                  {(fields, { add, remove, move }) => (
                    <>
                      <div className="ext-proxy-list">
                        {editorMode === 'simple' ? (
                          fields.map((field, index) => (
                            <Card
                              key={field.key}
                              size="small"
                              style={{ marginBottom: 10 }}
                              title={`Host #${index + 1}`}
                              extra={
                                <Space size="small">
                                  <Button
                                    size="small"
                                    type="text"
                                    icon={<CopyOutlined />}
                                    onClick={() => {
                                      const current = form.getFieldValue([
                                        'streamSettings', 'externalProxy', field.name,
                                      ]);
                                      const duplicate = duplicateSubscriptionProfile(current);
                                      duplicate.remark = duplicate.remark
                                        ? `${duplicate.remark} (${t('copy')})`
                                        : `Host ${index + 2}`;
                                      add(duplicate, field.name + 1);
                                    }}
                                  />
                                  <Button
                                    size="small"
                                    type="text"
                                    danger
                                    icon={<DeleteOutlined />}
                                    onClick={() => {
                                      if (fields.length <= 1) {
                                        toggleProfiles(false);
                                      } else {
                                        remove(field.name);
                                      }
                                    }}
                                  />
                                </Space>
                              }
                            >
                              <Row gutter={10}>
                                <Col xs={24} sm={6}>
                                  <Form.Item
                                    label="Force TLS"
                                    name={[field.name, 'forceTls']}
                                    initialValue="same"
                                    style={{ marginBottom: 8 }}
                                  >
                                    <Select options={FORCE_TLS_OPTIONS} />
                                  </Form.Item>
                                </Col>
                                <Col xs={24} sm={10}>
                                  <Form.Item
                                    label="Dest (IP / Domain)"
                                    name={[field.name, 'dest']}
                                    style={{ marginBottom: 8 }}
                                  >
                                    <Input placeholder="e.g. edge.example.com or 203.0.113.10" />
                                  </Form.Item>
                                </Col>
                                <Col xs={24} sm={8}>
                                  <Form.Item
                                    label="Port"
                                    name={[field.name, 'port']}
                                    style={{ marginBottom: 8 }}
                                  >
                                    <InputNumber min={1} max={65535} style={{ width: '100%' }} placeholder="443" />
                                  </Form.Item>
                                </Col>
                                <Col xs={24}>
                                  <Form.Item
                                    label="Remark"
                                    name={[field.name, 'remark']}
                                    style={{ marginBottom: 0 }}
                                  >
                                    <Input placeholder="Optional display remark in client config" />
                                  </Form.Item>
                                </Col>
                              </Row>
                            </Card>
                          ))
                        ) : (
                          fields.map((field, index) => (
                            <SubscriptionProfileEditor
                              key={field.key}
                              fieldName={field.name}
                              displayIndex={index + 1}
                              totalProfiles={fields.length}
                              form={form}
                              parentNetwork={parentNetwork}
                              parentSecurity={parentSecurity}
                              isDefaultProfile={index === 0}
                              onRemove={() => {
                                if (index > 0) remove(field.name);
                              }}
                              onDuplicate={() => {
                                const current = form.getFieldValue([
                                  'streamSettings', 'externalProxy', field.name,
                                ]);
                                const duplicate = duplicateSubscriptionProfile(current);
                                duplicate.remark = duplicate.remark
                                  ? `${duplicate.remark} (${t('copy')})`
                                  : `${t('pages.inbounds.form.subscriptionProfile')} ${index + 2}`;
                                add(duplicate, field.name + 1);
                              }}
                              onMoveUp={() => {
                                if (index > 1) move(field.name, field.name - 1);
                              }}
                              onMoveDown={() => {
                                if (index > 0) move(field.name, field.name + 1);
                              }}
                            />
                          ))
                        )}
                      </div>

                      <Button
                        className="ext-proxy-add"
                        block
                        type="dashed"
                        icon={<PlusOutlined />}
                        onClick={() => add(createSubscriptionProfileDraft(normalizeSubscriptionPort(watchedParentPort) ?? undefined))}
                      >
                        + Add Host (External Proxy)
                      </Button>
                    </>
                  )}
                </Form.List>
              </Form.Item>
            )}
          </>
        );
      }}
    </Form.Item>
  );
}
