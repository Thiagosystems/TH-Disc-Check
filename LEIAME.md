# TH DiskCheck

[English](README.md) | **Português**

Verifica se um pen drive, HD externo ou cartão de memória tem **de verdade** a capacidade que informa. Detecta unidades falsificadas e com defeito e mede a velocidade real.

Versão 1.1.0 · Windows 10/11 (64 bits) · por Thiagosystems

## Por que usar

Pen drives e cartões falsificados são programados para mostrar uma capacidade maior que a real (por exemplo, dizem ter 128 GB, mas só têm 8 GB). Ao passar do limite real, eles gravam por cima dos dados antigos sem avisar, e os arquivos se perdem. O Windows não percebe; só um teste de gravação e leitura revela.

## Como usar

1. Baixe o `THDiskCheck.exe` em [Releases](../../releases) e abra. Não precisa instalar nem ser administrador.
2. Conecte a unidade e clique nela na lista à esquerda (use **Atualizar** se ela não aparecer).
3. Escolha o tipo de teste e clique no botão vermelho.

Se o Windows mostrar "O Windows protegeu o computador", clique em **Mais informações** → **Executar assim mesmo**. O aviso aparece porque o programa não tem assinatura digital paga.

## Tipos de teste

| Teste | O que faz | Tempo |
|---|---|---|
| **Teste de capacidade** | Enche o espaço livre com dados de teste e lê tudo de volta. Prova a capacidade real. | De minutos a horas, conforme a velocidade da unidade |
| **Teste de velocidade** | Grava e lê 1 GB e mostra os MB/s reais. | Poucos minutos |
| **Verificar arquivos de teste** | Confere arquivos que ficaram de um teste anterior. | Igual à leitura do teste completo |

No teste de capacidade dá para limitar a quantidade (1, 4, 8, 16 ou 32 GB) para um teste mais rápido. Só o teste do espaço livre inteiro prova a capacidade total.

## Como ler o resultado

- **Capacidade VERDADEIRA**: todo o espaço livre foi gravado e voltou sem erro.
- **Nenhum erro na parte testada**: o teste parcial passou; rode o completo para ter certeza.
- **Unidade FALSA ou defeituosa**: parte dos dados voltou errada ou sumiu. O programa mostra a partir de onde os dados se perdem e a **capacidade real estimada**.
- **Unidade com DEFEITO**: poucos erros espalhados, típico de memória desgastada. Não guarde dados importantes nela.

O mapa colorido mostra o andamento: cinza = gravado, verde = conferido, vermelho = dados perdidos. Use **Salvar relatório na Área de Trabalho** para guardar o resultado em `.txt`.

## Segurança

- **Seus arquivos não são apagados.** O teste usa só o espaço livre, dentro da pasta `THDiskCheck` na unidade.
- A unidade do Windows (C:) é bloqueada para teste.
- Os arquivos de teste são apagados ao terminar (dá para desmarcar).
- Não remova a unidade durante o teste.

## Resultado mais confiável

1. Desmarque **Apagar os arquivos de teste ao terminar**.
2. Rode o **Teste de capacidade**.
3. Remova a unidade com segurança, conecte de novo.
4. Use **Verificar arquivos de teste**.

## Como funciona (técnico)

- Cada posição do disco recebe um padrão de dados único (gerado a partir de uma semente aleatória e da posição). Se a unidade "der a volta" e regravar o começo, a leitura não bate.
- Gravação e leitura são feitas sem o cache do Windows (`FILE_FLAG_NO_BUFFERING` + `FILE_FLAG_WRITE_THROUGH`), então o resultado vem da própria unidade, não da memória RAM.
- Arquivos de 1 GiB (compatível com FAT32), com cabeçalho que guarda posição e tamanho originais; arquivos truncados ou sumidos contam como perda.
- Comparação em setores de 4 KiB.

## Compilar a partir do código

Requer [Go](https://go.dev) 1.22 ou mais novo. Sem dependências externas.

```
go build -trimpath -ldflags "-H windowsgui -s -w" -o THDiskCheck.exe .
```

Testes automáticos (fora do Windows): `go test ./...`

| Arquivo | Conteúdo |
|---|---|
| `gui_windows.go` | Janela nativa (Win32/GDI) |
| `engine.go` | Gravação, verificação e veredito |
| `pattern.go` | Padrão de dados e cabeçalho |
| `io_windows.go` | E/S sem cache e lista de unidades |
| `io_other.go`, `web_main.go`, `ui/` | Versão de desenvolvimento para Linux |
| `engine_test.go` | Testes, inclusive simulação de unidade falsa |
