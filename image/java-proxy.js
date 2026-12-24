// Usage: node java-proxy.js TRUSTSTORE
// Java takes neither the proxy nor the CAs from the environment. Writes the CAs of
// SSL_CERT_FILE as a truststore and prints the options that make Java use it and the proxy of
// HTTPS_PROXY. The image has no keytool, so the store (the JKS format) is written here.
"use strict";
const fs = require("fs");
const { createHash, X509Certificate } = require("crypto");

const file = process.argv[2];
const { HTTPS_PROXY, NO_PROXY = "", SSL_CERT_FILE } = process.env;

const number = (bytes, value) => {
  const b = Buffer.alloc(bytes);
  if (bytes === 8) b.writeBigUInt64BE(BigInt(value));
  else b.writeUIntBE(value, 0, bytes);
  return b;
};
const text = (s) => Buffer.concat([number(2, Buffer.byteLength(s)), Buffer.from(s)]);

const certificates = fs.readFileSync(SSL_CERT_FILE, "utf8").match(/-----BEGIN CERTIFICATE-----[^-]+-----END CERTIFICATE-----/g);
const entries = certificates.map((pem, i) => {
  const der = new X509Certificate(pem).raw;
  return Buffer.concat([number(4, 2), text(`ca${i}`), number(8, 0), text("X.509"), number(4, der.length), der]);
});
const store = Buffer.concat([number(4, 0xfeedfeed), number(4, 2), number(4, entries.length), ...entries]);
// The format's checksum, over a password that guards nothing: the certificates are public.
const password = Buffer.from("changeit", "utf16le").swap16();
fs.writeFileSync(file, Buffer.concat([store, createHash("sha1").update(password).update("Mighty Aphrodite").update(store).digest()]));

const proxy = new URL(HTTPS_PROXY);
const direct = NO_PROXY.split(",").filter(Boolean).join("|");
console.log(
  [
    `-Djavax.net.ssl.trustStore=${file}`,
    "-Djavax.net.ssl.trustStorePassword=changeit",
    ...["http", "https"].flatMap((p) => [`-D${p}.proxyHost=${proxy.hostname}`, `-D${p}.proxyPort=${proxy.port || 80}`]),
    // Maven's own download code asks for this before it looks at the proxy: 3.9, then 3.10.
    "-Daether.connector.http.useSystemProperties=true",
    "-Daether.transport.apache.useSystemProperties=true",
    ...(direct ? [`-Dhttp.nonProxyHosts=${direct}`] : []),
  ].join(" "),
);
