import { Buffer } from "node:buffer";

const INGEST_URL = "https://mail.alterfo.ru/api/inbound";
const MAX_BYTES = 10 * 1024 * 1024;

export default {
	async email(message, env) {
		if (message.rawSize > MAX_BYTES) {
			message.setReject("Message too large");
			return;
		}
		if (!env.MIRA_MAIL_INGEST_TOKEN) {
			throw new Error("MIRA_MAIL_INGEST_TOKEN is missing");
		}
		const raw = await new Response(message.raw).arrayBuffer();
		if (raw.byteLength > MAX_BYTES) {
			message.setReject("Message too large");
			return;
		}
		const body = JSON.stringify({
			from: message.from,
			to: message.to,
			raw: Buffer.from(raw).toString("base64"),
		});
		const response = await fetch(INGEST_URL, {
			method: "POST",
			headers: {
				Authorization: `Bearer ${env.MIRA_MAIL_INGEST_TOKEN}`,
				"Content-Type": "application/json",
			},
			body,
		});
		if (!response.ok) {
			throw new Error(`Mira Mail ingest failed (${response.status})`);
		}
	},
};
