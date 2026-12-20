import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { useMutation } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Checkbox,
  Col,
  Collapse,
  Flex,
  Form,
  Input,
  InputNumber,
  Progress,
  Row,
  Select,
  Tag,
  Typography,
} from 'antd';
import { FormField } from '@/components/form/rhf';
import type {
  PlanAccount,
  PlanCatalog,
  PlanChange,
  PlanPeriod,
  PlanProduct,
} from '@/generated/zod';
import { RandomUtil } from '@/utils';
import { bytes, date, money, order } from './api';
import { CycleFields, RuleFields, scaled, SpeedField } from './PlanFields';

function Period({ p, zone }: { p: PlanPeriod; zone: string }) {
  const { t } = useTranslation();
  return (
    <Flex vertical gap={10}>
      <div className="plan-rule">
        <Flex align="center" justify="space-between" wrap gap={8}>
          <Typography.Text strong>
            {p.items[0]?.product.name} · {money(p.cost)}
          </Typography.Text>
          <Typography.Text type="secondary">
            {date(p.start, zone)} – {date(p.end, zone)} · {zone}
          </Typography.Text>
        </Flex>
        <Flex justify="space-between" wrap gap={6}>
          <Typography.Text>
            {t('plans.pool')} · {bytes(p.used)} / {bytes(p.total)}
          </Typography.Text>
          <Typography.Text strong>
            {p.used > p.total ? t('plans.over') : t('plans.left')}{' '}
            {bytes(Math.abs(p.total - p.used))}
          </Typography.Text>
        </Flex>
        <Progress
          percent={Math.min(100, (p.used / p.total) * 100)}
          status={p.used >= p.total ? 'exception' : 'normal'}
          showInfo={false}
          size="small"
        />
      </div>
      {p.lines.map((l) => (
        <div key={l.rule.inboundId} className="plan-line">
          <Flex justify="space-between" wrap align="center" gap={8}>
            <Typography.Text strong>{l.name}</Typography.Text>
            <Tag color={l.blocked ? 'orange' : 'green'}>{t(`plans.${l.blocked || 'active'}`)}</Tag>
          </Flex>
          <Typography.Text type="secondary">
            {[
              l.source,
              t(`plans.${l.rule.mode}`),
              l.rule.ratio ? l.rule.ratio / 1000 + '×' : '',
              l.rule.speed ? l.rule.speed + ' Mbps · ' + t(`plans.${l.speedSource}`) : '',
            ]
              .filter(Boolean)
              .join(' · ')}
          </Typography.Text>
          <Flex gap={14} wrap>
            <span>
              {t('plans.actual')} {bytes(l.used)}
              {l.rule.limit ? ' / ' + bytes(l.rule.limit) : ''}
            </span>
            {l.rule.limit > 0 && (
              <span>
                {t('plans.left')} {bytes(l.rule.limit - l.used)}
              </span>
            )}
            {l.rule.mode !== 'independent' && (
              <span>
                {t('plans.charged')} {bytes(l.charged)}
              </span>
            )}
          </Flex>
        </div>
      ))}
    </Flex>
  );
}

interface Props {
  catalog: PlanCatalog;
  account: PlanAccount;
  reload: () => Promise<unknown>;
  showCatalog: () => void;
}
function Checkout({
  catalog,
  account,
  reload,
  kind,
  cancel,
  showCatalog,
}: { kind: string; cancel: () => void } & Props) {
  const { t } = useTranslation();
  const { state, email } = account;
  const renew = kind === 'renew';
  const products = catalog.products.filter((p) => p.kind === kind && !p.stopped);
  const initial = (p?: PlanProduct): PlanChange => ({
    email,
    action: kind === 'main' ? 'open' : renew ? 'renew' : 'add',
    version: state.version,
    productId: p?.id ?? 0,
    productVersion: p?.version ?? 0,
    quantity: 1,
    requestId: RandomUtil.randomUUID(),
    ...(!p
      ? {}
      : {
          price: p.price,
          speed: p.speed,
          lines: p.lines,
          ...(kind === 'main' ? { start: catalog.today, unit: p.unit, step: p.step } : {}),
        }),
  });
  const methods = useForm<PlanChange>({ defaultValues: initial(products[0]) });
  const productId = useWatch({ control: methods.control, name: 'productId' });
  const selected = products.find((p) => p.id === productId);
  const next = state.future.at(-1) ?? state.current;
  const preview = useMutation({ mutationFn: (c: PlanChange) => order(c, false) });
  const commit = useMutation({
    mutationFn: (c: PlanChange) => order(c, true),
    onSuccess: async () => {
      await reload();
      cancel();
    },
  });
  const error = commit.error || preview.error;
  const back = (
    <Button disabled={commit.isPending || preview.isPending} onClick={cancel}>
      {t('cancel')}
    </Button>
  );
  if (preview.data && preview.variables) {
    const quoted = preview.data;
    const period = renew
      ? (quoted.state.future.at(-1) ?? quoted.state.current)
      : quoted.state.current;
    const removed = quoted.removed.map(
      (id) => catalog.inbounds.find((i) => i.id === id)?.name ?? '#' + id,
    );
    const change = { ...preview.variables, remove: quoted.removed };
    return (
      <Flex vertical gap={14}>
        <Typography.Title level={5}>
          {t('plans.review')} · {t(`plans.${kind}`)}
        </Typography.Title>
        {removed.length > 0 && (
          <Alert
            type="warning"
            showIcon
            title={t('plans.detach')}
            description={removed.join('、')}
          />
        )}
        {kind === 'main' && <Alert type="info" showIcon title={t('plans.takeover')} />}
        {kind === 'data' && (
          <Typography.Text>
            {t('plans.left')} {bytes(state.current.total - state.current.used)} →{' '}
            {bytes(period.total - period.used)}
          </Typography.Text>
        )}
        <Period p={period} zone={quoted.state.zone} />
        {quoted.quote.items.map((i, index) => (
          <Flex key={index} justify="space-between">
            <span>
              {i.product.name} × {i.quantity}
            </span>
            <strong>{money(i.price * i.quantity)}</strong>
          </Flex>
        ))}
        {error && <Alert type="error" showIcon title={error.message} />}
        <Flex gap={8} align="center" justify="end" wrap className="plan-footer">
          <Button
            disabled={commit.isPending}
            onClick={() => {
              preview.reset();
              commit.reset();
            }}
          >
            {t('edit')}
          </Button>
          <Button type="primary" loading={commit.isPending} onClick={() => commit.mutate(change)}>
            {t('confirm')} · {money(quoted.quote.amount)}
          </Button>
        </Flex>
      </Flex>
    );
  }
  if (!renew && !selected)
    return (
      <Flex vertical gap={12}>
        <Alert type="info" title={t('plans.empty')} />
        <Flex gap={8}>
          {back}
          <Button onClick={showCatalog}>{t('plans.catalog')}</Button>
        </Flex>
      </Flex>
    );
  return (
    <FormProvider {...methods}>
      <Form layout="vertical" component="div" className="plan-form">
        <Flex vertical gap={14}>
          <Typography.Title level={5}>{t(`plans.${kind}`)}</Typography.Title>
          {renew ? (
            <>
              <Typography.Text>{t('plans.renewHint')}</Typography.Text>
              {next.items.map((it, i) =>
                it.product.kind === 'data' ? null : (
                  <Flex gap={8} justify="space-between" key={i}>
                    <Checkbox
                      defaultChecked
                      disabled={i === 0}
                      onChange={(e) => {
                        const skip = methods.getValues('skip') ?? [];
                        methods.setValue(
                          'skip',
                          e.target.checked ? skip.filter((j) => j !== i) : [...skip, i],
                        );
                      }}
                    >
                      {it.product.name}
                    </Checkbox>
                    <span>{money(it.price)}</span>
                  </Flex>
                ),
              )}
            </>
          ) : (
            <>
              <Select
                aria-label={t(`plans.${kind}`)}
                value={productId}
                onChange={(id) => methods.reset(initial(products.find((p) => p.id === id)))}
                options={products.map((p) => ({
                  value: p.id,
                  label: [p.name, p.bytes ? bytes(p.bytes) : '', money(p.price)]
                    .filter(Boolean)
                    .join(' · '),
                }))}
              />
              <Row gutter={12}>
                <Col xs={12} sm={8}>
                  <FormField name="price" label={t('plans.deal')} transform={scaled(100)}>
                    <InputNumber min={0} precision={2} style={{ width: '100%' }} />
                  </FormField>
                </Col>
                {kind === 'data' ? (
                  <Col span={10}>
                    <FormField name="quantity" label={t('plans.quantity')}>
                      <InputNumber min={1} max={100} precision={0} />
                    </FormField>
                  </Col>
                ) : (
                  <Col xs={12} sm={8}>
                    <SpeedField />
                  </Col>
                )}
                {kind === 'main' && (
                  <>
                    <Col xs={24} sm={8}>
                      <FormField name="start" label={t('plans.start')}>
                        <Input type="date" />
                      </FormField>
                    </Col>
                    <Col xs={24} sm={12}>
                      <CycleFields />
                    </Col>
                  </>
                )}
              </Row>
              {kind !== 'data' && <RuleFields options={catalog.inbounds} locked />}
              {kind === 'nodes' &&
                selected?.lines.some((l) =>
                  state.current.lines.some((v) => v.rule.inboundId === l.inboundId),
                ) && (
                  <FormField name="replace" valueProp="checked">
                    <Checkbox>{t('plans.replace')}</Checkbox>
                  </FormField>
                )}
            </>
          )}
          {error && <Alert type="error" showIcon title={error.message} />}
          <Flex justify="end" gap={8} className="plan-footer">
            {back}
            <Button
              type="primary"
              loading={preview.isPending}
              onClick={methods.handleSubmit((v) => preview.mutate(v))}
            >
              {t('plans.review')}
            </Button>
          </Flex>
        </Flex>
      </Form>
    </FormProvider>
  );
}

export default function Account(props: Props) {
  const { t } = useTranslation();
  const { account } = props;
  const { state } = account;
  const [kind, setKind] = useState('');
  const opened = state.version > 0;
  const disabled = state.current.lines.some((l) => l.blocked === 'expired');
  if (kind) return <Checkout key={kind} {...props} kind={kind} cancel={() => setKind('')} />;
  return (
    <Flex vertical gap={14}>
      {!account.enabled && <Alert type="warning" showIcon title={t('plans.manual')} />}
      {account.pending.length > 0 && (
        <Alert
          showIcon
          type="warning"
          title={t('plans.pending') + ' · ' + account.pending.join(', ')}
        />
      )}
      {!opened ? (
        <Checkout {...props} kind="main" cancel={props.showCatalog} />
      ) : (
        <>
          <Flex justify="space-between" wrap gap={10} align="center">
            <Typography.Text strong>
              {t('plans.until')} {date(state.until, state.zone)}
            </Typography.Text>
            <Flex gap={8} wrap>
              <Button disabled={disabled} onClick={() => setKind('data')}>
                {t('plans.addData')}
              </Button>
              <Button disabled={disabled} onClick={() => setKind('nodes')}>
                {t('plans.addNodes')}
              </Button>
              <Button type="primary" onClick={() => setKind('renew')}>
                {t('plans.renew')}
              </Button>
            </Flex>
          </Flex>
          <Period p={state.current} zone={state.zone} />
          <Collapse
            size="small"
            items={[
              {
                key: 'history',
                label: t('plans.history'),
                children: account.history.map((q) => (
                  <div className="plan-line" key={q.requestId}>
                    <Flex justify="space-between" wrap>
                      <strong>
                        {q.items.map((i) => i.product.name + ' × ' + i.quantity).join(' + ')}
                      </strong>
                      <strong>{money(q.amount)}</strong>
                    </Flex>
                    <Typography.Text type="secondary">
                      {new Date(q.created).toLocaleString()} · {q.actor} ·{' '}
                      {date(q.start, state.zone)} – {date(q.end, state.zone)}
                    </Typography.Text>
                  </div>
                )),
              },
            ]}
          />
        </>
      )}
    </Flex>
  );
}
