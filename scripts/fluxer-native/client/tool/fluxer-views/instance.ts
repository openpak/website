// SPDX-License-Identifier: AGPL-3.0-or-later
export const community = 'https://community.openpak.org';

export function checkInput(input: string) {
	if (![community, community + '/', community + '/api', community + '/api/'].includes(input)) {
		throw Error('OpenPak Community connects only to community.openpak.org');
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
}) {
	checkInput(snapshot.apiEndpoint);
	checkInput(snapshot.apiPublicEndpoint);
	if (snapshot.gatewayEndpoint !== 'wss://community.openpak.org/gateway')
		throw Error('Unexpected Community gateway');
	for (const endpoint of [
		snapshot.mediaEndpoint,
		snapshot.staticCdnEndpoint,
		snapshot.webAppEndpoint,
		snapshot.uploadRelayEndpoint,
	]) {
		if (endpoint == null) continue;
		const url = new URL(endpoint);
		if (url.origin !== community || url.username || url.password)
			throw Error('Unexpected Community endpoint');
	}
}
