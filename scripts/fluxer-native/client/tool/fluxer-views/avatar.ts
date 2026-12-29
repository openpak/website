// SPDX-License-Identifier: AGPL-3.0-or-later

/** Called after crop or Skip, and only for the shared OpenPak account. */
export async function prepareAccountAvatar(url: string): Promise<string> {
	if (!/^data:image\/[^;,]+;base64,/i.test(url)) throw new Error('Expected an image');
	const image = new Image();
	image.src = url;
	await image.decode();
	const {naturalWidth: width, naturalHeight: height} = image;
	const edge = Math.max(width, height);
	if (!width || !height) throw new Error('Empty image');
	const payload = url.slice(url.indexOf(',') + 1);
	const bytes = (payload.length / 4) * 3 - (payload.endsWith('==') ? 2 : payload.endsWith('=') ? 1 : 0);
	if (edge <= 4096 && bytes <= 4 * 1024 * 1024 &&
		(url.startsWith('data:image/png;base64,iVBORw0KGgo') || url.startsWith('data:image/jpeg;base64,/9j/'))) {
		return url;
	}
	const scale = Math.min(1, 512 / edge);
	const canvas = document.createElement('canvas');
	canvas.width = Math.max(1, Math.round(width * scale));
	canvas.height = Math.max(1, Math.round(height * scale));
	const ctx = canvas.getContext('2d');
	if (!ctx) throw new Error('Cannot prepare image');
	ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
	const png = canvas.toDataURL('image/png');
	if (!png.startsWith('data:image/png;base64,')) throw new Error('Cannot encode image');
	return png;
}
