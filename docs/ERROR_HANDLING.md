# Error handling and language conventions

English is the default for source code, symbols, comments, routes, database identifiers, machine states, technical errors, logs and test diagnostics. Portuguese is restricted to user-facing content, localization resources and fixtures that test the localized experience. Existing translated product documentation is retained.

## Go conventions

- Use explicit error returns. Check each fallible call at its boundary. Do not use panic for expected authentication, validation, network or database failures.
- Return a typed error when crossing a component boundary. Use the stable codes in internal/platform/fault/codes.go. Provide an English operation identifying the failed step.
- Keep the original error as Cause. errors.Is and errors.As can inspect it. Never return the raw dependency message to the browser or logger.
- Distinguish sql.ErrNoRows from driver failures. Handle duplicate accounts separately from database outages. Roll back unfinished transactions and handle rollback errors except the expected sql.ErrTxDone.
- The HTTP boundary recovers unexpected panics and reports UNEXPECTED_PANIC. If a response is already committed, abort it instead of writing a second status.
- Do not swallow errors from asynchronous tasks. Local SMTP uses bounded network deadlines and a correlated diagnostic when delivery fails.

Example:

```go
if err := db.PingContext(ctx); err != nil {
    return fault.New(
        fault.CodeDatabaseUnavailable,
        "database.ping",
        http.StatusServiceUnavailable,
        err,
    )
}
```

## Response and logging

| Error code | Example operation | HTTP status |
|---|---|---:|
| INVALID_FORM | auth.login | 400 |
| INVALID_CREDENTIALS | auth.login | 401 |
| INVALID_FACTOR | mfa.verify | 401 |
| CROSS_ORIGIN_DENIED | http.origin | 403 |
| RESOURCE_NOT_FOUND | http.route | 404 |
| METHOD_NOT_ALLOWED | http.route | 405 |
| ACCOUNT_ALREADY_EXISTS | account.create | 409 (account creation currently uses CLI) |
| RATE_LIMIT_EXCEEDED | auth.rate_limit | 429 |
| UNEXPECTED_PANIC | http.handler | 500 |
| DATABASE_UNAVAILABLE | database.ping | 503 |
| DATABASE_QUERY_FAILED | auth.session | 503 |
| MAIL_DELIVERY_FAILED | mail.deliver | asynchronous diagnostic |
| OAUTH_EXCHANGE_FAILED | oauth.exchange | 503 |

The HTTP response includes X-Error-Code and X-Request-ID for application errors. The localized message in web/messages.go remains safe for the user. A recovery request intentionally returns the same result for unknown accounts and simulated mailbox delivery failures. The latter is visible in logs.

Structured log example with fictitious values:

```json
{
  "level": "ERROR",
  "msg": "request_failed",
  "error_code": "DATABASE_UNAVAILABLE",
  "operation": "database.ping",
  "status": 503,
  "request_id": "example-request-id",
  "cause_type": "*pq.Error",
  "sqlstate": "08006"
}
```

Do not log raw driver or OAuth errors, panic values, request URLs with queries, tokens, passwords, MFA secrets, email addresses, clinical data or recovery codes. Dependency error types and SQLSTATE are allowlisted diagnostics. Successful HTTP access logs use registered route patterns.

## JavaScript

Use try/catch only for operations where an exception is expected and recoverable. For example, localStorage may be unavailable. Log an English code and operation with a safe error type, then preserve the current theme in memory. Avoid empty catch blocks and dumping error objects or sensitive payloads.

## Tests

For a new failure case verify status, stable code, correct operation, privacy of the response/log and behavior after failure. Verify error wrapping with errors.Is and errors.As. Test rejection independently of failures in dependencies. Keep integration tests in the disposable PostgreSQL database.

## Routes

Application routes use English from this revision onward, including /account, /second-factor, /security/password, /security/setup-mfa, /security/confirm-mfa, /security/disable-mfa, /security/link-google, /security/unlink-google, /recover, /recover/confirm, /email/send and /email/confirm. Old Portuguese URLs are not retained because the application is still under local development. The registered Google OAuth callback remains /google/callback.
