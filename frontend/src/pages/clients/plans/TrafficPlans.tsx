import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Drawer, Spin } from 'antd';
import { useAccount, useCatalog } from './api';
import Catalog from './Catalog';
import Account from './Account';
import './plans.css';

export default function TrafficPlans({
  email,
  open,
  close,
  refresh,
}: {
  email: string;
  open: boolean;
  close: () => void;
  refresh: () => unknown;
}) {
  const { t } = useTranslation();
  const [browse, setBrowse] = useState(!email);
  const catalog = useCatalog();
  const account = useAccount(email);
  const error = catalog.error || (!browse && account.error);
  return (
    <Drawer
      open={open}
      onClose={close}
      size="min(680px,100vw)"
      title={browse ? t('plans.catalog') : t('plans.manage') + ' · ' + email}
      extra={
        email ? (
          <Button onClick={() => setBrowse(!browse)}>{browse ? email : t('plans.catalog')}</Button>
        ) : null
      }
    >
      {error ? (
        <Alert type="error" showIcon title={error.message} />
      ) : !catalog.data ? (
        <Spin />
      ) : browse ? (
        <Catalog catalog={catalog.data} reload={catalog.refetch} />
      ) : account.data ? (
        <Account
          account={account.data}
          catalog={catalog.data}
          showCatalog={() => setBrowse(true)}
          reload={() => Promise.all([account.refetch(), refresh()])}
        />
      ) : (
        <Spin />
      )}
    </Drawer>
  );
}
