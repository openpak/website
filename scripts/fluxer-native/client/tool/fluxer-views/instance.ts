// SPDX-License-Identifier: AGPL-3.0-or-later
export const community = 'https://community.openpak.org';

export function checkInput(input: string) {
	if (![community, community + '/', community + '/api', community + '/api/'].includes(input)) {
		throw Error('OpenPak Community connects only to community.openpak.org');
	}
}

function checkService(endpoint: unknown) {
	if (typeof endpoint !== 'string') throw Error('Missing Community endpoint');
	const url = new URL(endpoint);
	if (url.protocol !== 'https:' || url.origin !== community || url.username || url.password)
		throw Error('Unexpected Community endpoint');
}

// Validate the discovery document before desktop can cache its connection plan.
export function checkDiscovery(endpoints: Record<string, unknown>) {
	for (const key of ['api', 'api_client', 'api_public']) {
		const value = endpoints[key];
		if (typeof value !== 'string') throw Error('Missing Community API');
		checkInput(value);
	}
	if (endpoints.gateway !== 'wss://community.openpak.org/gateway')
		throw Error('Unexpected Community gateway');
	for (const key of ['media', 'static_cdn', 'webapp', 'marketing', 'admin', 'invite', 'gift']) {
		checkService(endpoints[key]);
	}
	for (const key of ['api_transport', 'upload_relay', 'docs']) {
		if (endpoints[key] != null) checkService(endpoints[key]);
	}
}

export function checkInstance(snapshot: {
	apiEndpoint: string;
	apiPublicEndpoint: string;
	gatewayEndpoint: string;
	mediaEndpoint: string;
	uploadRelayEndpoint?: string | null;
	webAppEndpoint: string;
	staticCdnEndpoint: string;
	marketingEndpoint: string;
	adminEndpoint: string;
	inviteEndpoint: string;
	giftEndpoint: string;
}) {
	checkInput(snapshot.apiEndpoint);
	checkInput(snapshot.apiPublicEndpoint);
	if (snapshot.gatewayEndpoint !== 'wss://community.openpak.org/gateway')
		throw Error('Unexpected Community gateway');
	for (const endpoint of [
		snapshot.mediaEndpoint,
		snapshot.staticCdnEndpoint,
		snapshot.webAppEndpoint,
		snapshot.marketingEndpoint,
		snapshot.adminEndpoint,
		snapshot.inviteEndpoint,
		snapshot.giftEndpoint,
	]) {
		checkService(endpoint);
	}
	if (snapshot.uploadRelayEndpoint != null) checkService(snapshot.uploadRelayEndpoint);
}
