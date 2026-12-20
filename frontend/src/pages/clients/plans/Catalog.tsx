import { useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useMutation } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Col,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Row,
  Segmented,
  Tag,
  Typography,
} from 'antd';
import { FormField, rhfZodValidate } from '@/components/form/rhf';
import { PlanProductSchema, type PlanProduct, type PlanCatalog } from '@/generated/zod';
import { bytes, money, saveProduct } from './api';
import { scaled, GB, SpeedField, CycleFields, RuleFields } from './PlanFields';

function fresh(kind: string): PlanProduct {
  return {
    id: 0,
    version: 0,
    kind,
    name: '',
    price: 0,
    bytes: kind === 'nodes' ? 0 : 100 * GB,
    unit: 'month',
    step: 1,
    stopped: false,
    speed: 0,
    lines: [],
  };
}
export default function Catalog({
  catalog,
  reload,
}: {
  catalog: PlanCatalog;
  reload: () => Promise<unknown>;
}) {
  const { t } = useTranslation();
  const [kind, setKind] = useState('main');
  const [editing, edit] = useState(false);
  const methods = useForm<PlanProduct>({ defaultValues: fresh(kind) });
  const save = useMutation({
    mutationFn: saveProduct,
    onSuccess: async () => {
      await reload();
      edit(false);
    },
  });
  const start = (p: PlanProduct) => {
    save.reset();
    methods.reset(p);
    edit(true);
  };
  const products = catalog.products.filter((p) => p.kind === kind);
  const error = save.error && <Alert showIcon type="error" title={save.error.message} />;
  if (editing)
    return (
      <FormProvider {...methods}>
        <Form layout="vertical" component="div" className="plan-form">
          <Flex vertical gap={14}>
            <Typography.Title level={5}>{t(`plans.${kind}`)}</Typography.Title>
            <Row gutter={12}>
              <Col xs={14} sm={16}>
                <FormField
                  name="name"
                  label={t('plans.name')}
                  rules={{ validate: rhfZodValidate(PlanProductSchema.shape.name.trim().min(1)) }}
                  required
                >
                  <Input maxLength={60} autoFocus />
                </FormField>
              </Col>
              <Col xs={10} sm={8}>
                <FormField name="price" label={t('plans.price')} transform={scaled(100)}>
                  <InputNumber min={0} precision={2} style={{ width: '100%' }} />
                </FormField>
              </Col>
              {kind !== 'nodes' && (
                <Col xs={12} sm={7}>
                  <FormField
                    name="bytes"
                    label={t('plans.capacity')}
                    transform={scaled(GB)}
                    rules={{ validate: rhfZodValidate(PlanProductSchema.shape.bytes.positive()) }}
                  >
                    <InputNumber min={0.001} precision={3} style={{ width: '100%' }} />
                  </FormField>
                </Col>
              )}
              {kind !== 'data' && (
                <Col xs={12} sm={7}>
                  <SpeedField />
                </Col>
              )}
              {kind === 'main' && (
                <Col xs={24} sm={10}>
                  <CycleFields />
                </Col>
              )}
            </Row>
            {kind !== 'data' && <RuleFields options={catalog.inbounds} />}
            {error}
            <Flex justify="end" gap={8} className="plan-footer">
              <Button
                disabled={save.isPending}
                onClick={() => {
                  edit(false);
                  save.reset();
                }}
              >
                {t('cancel')}
              </Button>
              <Button
                type="primary"
                loading={save.isPending}
                onClick={methods.handleSubmit((p) => save.mutate(p))}
              >
                {t('save')}
              </Button>
            </Flex>
          </Flex>
        </Form>
      </FormProvider>
    );
  return (
    <Flex vertical gap={14}>
      <Flex justify="space-between" align="center" wrap gap={8}>
        <Segmented
          value={kind}
          onChange={setKind}
          options={['main', 'data', 'nodes'].map((value) => ({
            value,
            label: t(`plans.${value}`),
          }))}
        />
        <Button type="primary" onClick={() => start(fresh(kind))}>
          {t('create')} · {t(`plans.${kind}`)}
        </Button>
      </Flex>
      {error}
      {products.length === 0 && (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={t('plans.empty')} />
      )}
      {products.map((p) => (
        <div className="plan-rule" key={p.id}>
          <Flex justify="space-between" align="center" gap={12} wrap>
            <Flex gap={4} vertical>
              <Flex align="center" gap={8}>
                <Typography.Text strong>{p.name}</Typography.Text>
                <Tag>v{p.version}</Tag>
                {p.stopped && <Tag color="orange">{t('plans.stopped')}</Tag>}
              </Flex>
              <Typography.Text type="secondary">
                {[
                  p.bytes ? bytes(p.bytes) : '',
                  p.lines.length ? p.lines.length + ' ' + t('plans.lines') : '',
                  p.speed ? p.speed + ' Mbps' : '',
                  kind === 'main' ? p.step + ' ' + t(`plans.${p.unit}`) : '',
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </Typography.Text>
            </Flex>
            <Typography.Text strong>{money(p.price)}</Typography.Text>
          </Flex>
          <Flex gap={4} justify="end" wrap>
            <Button size="small" type="link" onClick={() => start(p)}>
              {t('edit')}
            </Button>
            <Button
              size="small"
              type="link"
              onClick={() =>
                start({ ...p, id: 0, version: 0, stopped: false, name: p.name + ' · ' + t('copy') })
              }
            >
              {t('copy')}
            </Button>
            <Button
              size="small"
              type="text"
              danger={!p.stopped}
              disabled={save.isPending}
              onClick={() => save.mutate({ ...p, stopped: !p.stopped })}
            >
              {t(p.stopped ? 'plans.resume' : 'plans.stop')}
            </Button>
          </Flex>
        </div>
      ))}
    </Flex>
  );
}
