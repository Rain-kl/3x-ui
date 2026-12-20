import { selectTagRender } from '@/components/form';
import { useTranslation } from 'react-i18next';
import { useFormContext, useWatch } from 'react-hook-form';
import { Button, Col, Flex, InputNumber, Row, Select, Typography } from 'antd';
import { DeleteOutlined } from '@ant-design/icons';
import { FormField, rhfZodValidate } from '@/components/form/rhf';
import { PlanProductSchema, type PlanInbound, type PlanRule } from '@/generated/zod';

export const scaled = (factor: number) => ({
  input: (v: unknown) => (v == null ? undefined : Number(v) / factor),
  output: (v: unknown) => Math.round(Number(v) * factor),
});
export const GB = 1024 ** 3;
const full = { width: '100%' };
export function CycleFields() {
  const { t } = useTranslation();
  return (
    <Flex gap={8}>
      <FormField
        name="step"
        label={t('plans.cycle')}
        rules={{ validate: rhfZodValidate(PlanProductSchema.shape.step.min(1).max(366)) }}
      >
        <InputNumber min={1} max={366} precision={0} style={{ width: 78 }} />
      </FormField>
      <FormField name="unit" label={t('plans.unit')} style={{ flex: 1 }}>
        <Select
          options={['day', 'week', 'month'].map((value) => ({ value, label: t(`plans.${value}`) }))}
        />
      </FormField>
    </Flex>
  );
}
export function SpeedField() {
  const { t } = useTranslation();
  return (
    <FormField
      name="speed"
      label={t('plans.speed')}
      tooltip={t('plans.inherit')}
      transform={scaled(1)}
    >
      <InputNumber min={0} max={1000000} precision={0} style={full} />
    </FormField>
  );
}

export function RuleFields({
  options,
  locked = false,
}: {
  options: PlanInbound[];
  locked?: boolean;
}) {
  const { t } = useTranslation();
  const { control, setValue } = useFormContext<{ lines: PlanRule[] }>();
  const lines = useWatch({ control, name: 'lines' }) ?? [];
  const add = (ids: number[]) => {
    const next = ids.map((inboundId) => ({
      inboundId,
      mode: 'pool',
      ratio: 0,
      speed: 0,
      limit: 0,
    }));
    setValue('lines', [...lines, ...next], { shouldDirty: true });
  };
  return (
    <Flex vertical gap={10}>
      <Typography.Text type="secondary">{t('plans.inherit')}</Typography.Text>
      {!locked && (
        <Select
          mode="multiple"
          aria-label={t('plans.pickLines')}
          tagRender={selectTagRender}
          showSearch={{ optionFilterProp: 'label' }}
          value={[]}
          onChange={add}
          placeholder={t('plans.pickLines')}
          style={full}
          options={options
            .filter((o) => !lines.some((l) => l.inboundId === o.id))
            .map((o) => ({
              value: o.id,
              disabled: !!o.unavailable,
              label: [o.name, o.unavailable].filter(Boolean).join(' · '),
            }))}
        />
      )}
      {lines.map((line, i) => {
        const ib = options.find((o) => o.id === line.inboundId);
        const independent = line.mode === 'independent';
        return (
          <div key={line.inboundId} className="plan-rule">
            <Flex align="center" justify="space-between" gap={8}>
              <Typography.Text strong>{ib?.name ?? '#' + line.inboundId}</Typography.Text>
              {!locked && (
                <Button
                  type="text"
                  danger
                  icon={<DeleteOutlined aria-hidden />}
                  aria-label={t('remove')}
                  onClick={() =>
                    setValue(
                      'lines',
                      lines.filter((_, j) => j !== i),
                    )
                  }
                />
              )}
            </Flex>
            {ib?.unavailable && <Typography.Text type="danger">{ib.unavailable}</Typography.Text>}
            <Row gutter={10}>
              <Col xs={12} sm={8}>
                <FormField
                  name={['lines', i, 'mode']}
                  label={t('plans.mode')}
                  onAfterChange={(mode) => {
                    if (mode === 'pool') setValue(`lines.${i}.limit`, 0);
                    if (mode === 'independent') setValue(`lines.${i}.ratio`, 0);
                  }}
                >
                  <Select
                    options={['pool', 'capped', 'independent'].map((value) => ({
                      value,
                      label: t(`plans.${value}`),
                    }))}
                  />
                </FormField>
              </Col>
              <Col xs={12} sm={5}>
                <FormField
                  name={['lines', i, 'limit']}
                  transform={scaled(GB)}
                  label={t('plans.lineLimit')}
                >
                  <InputNumber style={full} min={0} precision={3} disabled={line.mode === 'pool'} />
                </FormField>
              </Col>
              <Col xs={12} sm={5}>
                <FormField
                  name={['lines', i, 'ratio']}
                  label={t('plans.ratio')}
                  transform={{ ...scaled(1000), input: (v) => (v ? Number(v) / 1000 : undefined) }}
                >
                  <InputNumber
                    style={full}
                    min={0}
                    max={100}
                    precision={3}
                    disabled={independent}
                    placeholder={independent ? '—' : String((ib?.ratio ?? 1000) / 1000)}
                  />
                </FormField>
              </Col>
              <Col xs={12} sm={6}>
                <FormField
                  name={['lines', i, 'speed']}
                  label={t('plans.speed')}
                  transform={scaled(1)}
                >
                  <InputNumber style={full} min={0} max={1000000} precision={0} />
                </FormField>
              </Col>
            </Row>
          </div>
        );
      })}
    </Flex>
  );
}

// Keep dynamically selected plan labels visible to the static i18n key check.
const planLabelKeys = [
  'plans.main', 'plans.data', 'plans.nodes', 'plans.capped', 'plans.independent',
  'plans.cap', 'plans.month', 'plans.week', 'plans.day', 'plans.active',
  'plans.scheduled', 'plans.expired', 'plans.partial', 'plans.exhausted',
  'plans.inbound', 'plans.line', 'plans.all', 'plans.none',
] as const;
void planLabelKeys;
