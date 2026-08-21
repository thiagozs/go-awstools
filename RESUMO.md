# Estado atual do projeto

O `go-awstools` usa AWS SDK for Go v2 e o S3 Transfer Manager para uploads e
downloads. A API antiga continua disponível, com aliases de compatibilidade para
`Options` e `CallBack`.

## Melhorias aplicadas

- cadeia padrão de credenciais do SDK preservada quando chaves estáticas não são
  fornecidas;
- dependências AWS atualizadas e `feature/s3/manager` removido;
- streaming com cancelamento por contexto e propagação de erros do callback;
- paginação completa de objetos;
- download atômico por arquivo temporário;
- escaping de `CopySource` e wrapping de erros com `%w`;
- interfaces internas para testes sem acesso real à AWS;
- CI com testes, race detector, vet e `govulncheck`.

## Validação local

```bash
make test-unit
make vet
make vuln
```

Consulte [README.md](README.md) para a API e [QUICKSTART.md](QUICKSTART.md) para
instruções de uso.
