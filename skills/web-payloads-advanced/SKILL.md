---
name: web-payloads-advanced
description: "Invoke this skill as a payload and testing reference for advanced web vulnerability classes: SSTI by template engine (Jinja2/Mako/Twig/Freemarker/Velocity/ERB/Handlebars/Pug/Smarty), advanced stored/reflected/DOM XSS and CSP bypass, HTTP request smuggling/desync and cache poisoning, file upload/LFI/RFI, SSRF and DNS rebinding, authentication/session brute force, TOTP, OAuth and session attacks. Full payload collection in references/."
tags:
  cwe: [CWE-79, CWE-89, CWE-918, CWE-434, CWE-94]
  attack: [T1190, T1059.007]
  class: [web, payload, xss, ssti, injection]
---

# Advanced web payloads and checklists

Authorized targets only. Use this skill when the `web-attack-methods` or `api-security-testing` skill identifies a class that needs concrete payloads and boundary variants. The complete payload collection is a reference file; load the section you need by searching its headings and reading the surrounding lines.

## References

- `references/web-payloads-advanced-en.md` — payloads and checklists for SSTI per engine, LDAP/XPath/CRLF/log injection, HPP, advanced XSS/CSP/CORS/postMessage/DOM clobbering, HTTP request smuggling and cache poisoning, file upload polyglots/LFI/RFI, SSRF/DNS rebinding, advanced auth/session attacks and TOTP brute force.
- `${SKILL_DIR}/references/web-payloads-advanced-en.md` — resolved absolute path inside the worker.

## Operating rules

1. Match the payload to the observed stack (engine, framework, parser, WAF); never fire a blind list without a detection oracle.
2. Keep destructive or state-changing payloads inside the authorized impact budget. Prove impact with the minimum required artifact; do not damage or exfiltrate real user data.
3. Record every confirmed result as verbatim request/response evidence and follow the pojun finding gates (see `pentest-output-standards`: `record_fact`, `report_finding`, `bind_finding_traffic`).
4. For each class, test variants systematically: encoding/decoding, whitespace, header placement, parameter pollution, HTTP/2 and chunked framing, redirects and alternate authorities. Remember that a denied destination stays denied through alternate spellings or routes.
