// SPDX-License-Identifier: AGPL-3.0-or-later
import {DELETE_ACCOUNT_DESCRIPTOR, PASSWORD_DESCRIPTOR, TWO_FACTOR_AUTHENTICATION_DESCRIPTOR} from '@app/features/i18n/utils/CommonMessageDescriptors';
import {Button} from '@app/features/ui/button/Button';
import {AccountSecurityCard, AccountSecurityRow} from '@app/features/user/components/modals/tabs/account_security_tab/AccountSecurityCard';
import {AUTHORIZED_APPS_DESCRIPTOR, DEVICES_DESCRIPTOR} from '@app/features/user/components/settings_utils/section_registry/SharedDescriptors';
import {Trans, useLingui} from '@lingui/react/macro';
import type {ComponentProps} from 'react';

type Tabs = typeof import('@app/features/user/components/modals/tabs/account_security_tab/AccountTab');
type Security = typeof import('@app/features/user/components/modals/tabs/account_security_tab/SecurityTab');
type Danger = typeof import('@app/features/user/components/modals/tabs/account_security_tab/DangerZoneTab');

// Open the account website without passing the current chat identity or session.
function AccountLink({section, label}: {section: 'password' | 'security' | 'delete'; label: string}) {
	return (
		<AccountSecurityRow label={label}>
			<a href={'https://openpak.org/account#' + section} target="_blank" rel="noopener noreferrer"
				aria-label={label + ' · openpak.org'} style={{textDecoration: 'underline'}}>openpak.org ↗</a>
		</AccountSecurityRow>
	);
}

export function AccountTabContent(_props: ComponentProps<Tabs['AccountTabContent']>) {
	const {i18n} = useLingui();
	return <AccountSecurityCard title="OpenPak">
		<AccountLink section="password" label={i18n._(PASSWORD_DESCRIPTOR)} />
	</AccountSecurityCard>;
}

export function SecurityTabContent({authorizedAppsSubmitting, onManageAuthorizedApps, onManageLinkedDevices}: ComponentProps<Security['SecurityTabContent']>) {
	const {i18n} = useLingui();
	const apps = i18n._(AUTHORIZED_APPS_DESCRIPTOR);
	const devices = i18n._(DEVICES_DESCRIPTOR);
	return <>
		<AccountSecurityCard title="OpenPak">
			<AccountLink section="security" label={i18n._(TWO_FACTOR_AUTHENTICATION_DESCRIPTOR)} />
		</AccountSecurityCard>
		{(onManageAuthorizedApps || onManageLinkedDevices) && <AccountSecurityCard title="OpenPak Community">
			{onManageAuthorizedApps && <AccountSecurityRow label={apps}>
				<Button small variant="secondary" submitting={authorizedAppsSubmitting} aria-label={apps} onClick={onManageAuthorizedApps}>
					<Trans>Manage</Trans>
				</Button>
			</AccountSecurityRow>}
			{onManageLinkedDevices && <AccountSecurityRow label={devices}>
				<Button small variant="secondary" aria-label={devices} onClick={onManageLinkedDevices}>
					<Trans>Manage</Trans>
				</Button>
			</AccountSecurityRow>}
		</AccountSecurityCard>}
	</>;
}

export function DangerZoneTabContent(_props: ComponentProps<Danger['DangerZoneTabContent']>) {
	const {i18n} = useLingui();
	return <AccountSecurityCard title="OpenPak">
		<AccountLink section="delete" label={'OpenPak · ' + i18n._(DELETE_ACCOUNT_DESCRIPTOR)} />
	</AccountSecurityCard>;
}
