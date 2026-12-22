# Secrets Manager

Commands live under `selectel secrets` (alias `selectel sm`). Run
`selectel secrets <resource> --help` for all flags.

The CLI uses the same credentials and project as for other products; no extra
configuration. `--region` is needed only if the service has different
endpoints in several regions; the CLI says so.

## Secrets

```bash
selectel secrets secret list
selectel secrets secret create --name tls-key --value-file ./tls.key --description "example.com"
selectel secrets secret get    tls-key
selectel secrets secret update tls-key --description "example.org"
selectel secrets secret delete tls-key --yes
```

The value is read only from a file or, with `--value-file -`, from stdin, so
that it stays out of the shell history and the process list. It is stored as
is: use `printf %s`, because `echo` adds a newline.

```bash
printf %s "$DB_PASSWORD" | selectel secrets secret create --name db-password --value-file -
```

## Reading a value

`secret access` is the only command that prints a value; the others show
metadata. It writes the value as is, whatever `--output` is:

```bash
DB_PASSWORD="$(selectel secrets secret access db-password)"
selectel secrets secret access db-password --version 2
selectel secrets secret access tls-key --file ./tls.key     # mode 0600
```

`$(...)` drops trailing newlines; use `--file` when every byte matters.

## Versions

A version is an immutable value. To change the value of a secret, add a
version; it becomes current at once unless `--no-activate` is set:

```bash
selectel secrets version list     -s db-password
selectel secrets version create   -s db-password --value-file ./password
selectel secrets version create   -s db-password --value-file ./password --no-activate
selectel secrets version activate -s db-password 3
```

Rollback is `version activate` with the previous version ID.
