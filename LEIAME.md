# Driver da Samsung SCX-3200 para Windows 11 em ARM64

[Read in English](README.md)

Imprime e digitaliza com uma Samsung SCX-3200 ligada por USB a um computador com Windows 11 ARM64 (notebooks Snapdragon e parecidos). Os drivers antigos da Samsung foram feitos para computadores Intel e AMD e não instalam nele.

Este é um projeto independente. Não é feito nem apoiado pela Samsung, pela HP ou pela Microsoft.

**[Baixar SCX3200-ARM64.zip](../../raw/main/download/SCX3200-ARM64.zip)** (versão 0.3.1)

## O que ele faz

**Impressão**

- A SCX-3200 vira uma impressora normal do Windows, para qualquer programa que imprime.
- 600 dpi em preto e branco, com os cinzas feitos de pontos.
- Papel: A4, Carta, Legal, Ofício, Folio, Executivo, B5 (JIS), A5, A6 e envelopes nº 10, DL, C5, C6 e Monarch.
- Várias cópias, bandeja principal ou alimentação manual, e cancelamento do trabalho.
- O Windows recebe os avisos de falta de papel e de impressora não encontrada.
- Um trabalho enviado com a máquina desligada espera ela voltar.
- Página de teste com moldura, régua, 16 tons de cinza e linhas finas.
- Arquivos JPEG, PNG e PWG raster podem ser impressos pela linha de comando.

**Digitalização**

- O scanner da SCX-3200 vira um dispositivo do Windows, para programas que usam a digitalização do próprio Windows, como o Paint.
- Colorido, tons de cinza ou preto e branco.
- 75, 100, 150, 200, 300, 600 ou 1200 dpi.
- O vidro inteiro ou uma parte dele.
- PDF, JPEG ou PNG.
- Uma página simples no navegador, em http://127.0.0.1:631/, digitaliza sem nenhum outro programa. Ela existe em português e inglês.
- Também atende por eSCL a programas como o NAPS2 (não testado) e funciona pela linha de comando.

**Uma janela para tudo**

- Botões para instalar, digitalizar, imprimir uma imagem ou a página de teste, ver o que está errado e remover o programa. O idioma, português ou inglês, é escolhido em uma lista.
- As mesmas funções existem como comandos do terminal.

**Privacidade**

- Nada sai do computador: não há conta, nuvem nem telemetria.
- Só este computador consegue usar a impressora e o scanner. O nome do scanner pode aparecer para outros aparelhos da rede.

**O que ele não faz**

- Frente e verso automático, porque a máquina não tem.
- Nível do toner.
- TWAIN: programas que só usam TWAIN podem não ver o scanner.
- Compartilhar a impressora ou o scanner com outros computadores.
- Outros modelos. Ele procura só o aparelho USB `04E8:3441`.

## Instalar

Você precisa do Windows 11 em ARM64 e da máquina ligada, conectada por USB. Não é preciso desligar nenhuma proteção do Windows.

O programa não tem assinatura digital, então o SmartScreen pode mostrar um aviso. Se o Controle Inteligente de Aplicativos estiver ativado, ele deve bloquear o programa. Nesse caso, pare aqui em vez de desligar a proteção.

### 1. A impressora

1. Baixe o zip, clique nele com o botão direito e escolha **Extrair tudo**.
2. Clique duas vezes em **SCX-3200** e aperte **1. Instalar a impressora**.
3. Aceite quando o Windows pedir permissão de administrador. Ele pede até duas vezes: para uma regra de firewall que impede outros aparelhos de usar o scanner e para adicionar a impressora.

A impressora aparece no Windows como **Samsung SCX-3200 Series**, e o menu Iniciar ganha o **SCX-3200**, que abre a mesma janela.

### 2. O scanner

O Windows não tem driver para a parte do scanner, então é preciso escolher o WinUSB, da Microsoft, à mão, uma vez só. Aperte **2. Ligar o scanner**: ele abre o Gerenciador de Dispositivos e mostra estes passos.

1. No **Gerenciador de Dispositivos**, ache a parte da SCX-3200 que está com aviso, em geral em **Outros dispositivos**.
2. Abra **Propriedades > Detalhes > IDs de Hardware** e confira se aparece `VID_04E8&PID_3441&MI_00`. Se aparecer `MI_01`, é a impressora: não mexa nela.
3. Clique com o botão direito e escolha **Atualizar driver > Procurar drivers no meu computador > Permitir que eu escolha em uma lista**.
4. Escolha **Dispositivos de barramento serial universal** (não os *controladores*), depois **WinUsb Device**, e aceite o aviso.
5. Aperte de novo **2. Ligar o scanner** e aceite o pedido de administrador.
6. Aperte **3. Adicionar ao Windows**. Na página das Configurações que abrir, clique em **Adicionar dispositivo**, espere aparecer **Samsung SCX-3200 Scanner** e clique em **Adicionar**.

Se você mudar o cabo USB de porta, pode ser preciso repetir os passos 1 a 5.

## Se algo der errado

- **Nada imprime nem digitaliza, em geral depois de reiniciar:** desligue a máquina, espere 10 segundos e ligue de novo. Veja o problema conhecido abaixo.
- **Para ver o que está errado:** aperte **Diagnóstico**. Deve aparecer `Impressora: OK` e `Scanner: OK`.
- **Se o Windows recusar a impressora:** em **Impressoras e scanners > Adicionar dispositivo > Adicionar manualmente**, escolha a opção de endereço IP ou nome do host, o tipo IPP e o endereço `http://127.0.0.1:631/ipp/print`.
- **Se o scanner não aparecer em Adicionar dispositivo:** abra um terminal na pasta **terminal** e rode `.\scx3200.exe instalar -scanner proprio`, que anuncia o scanner de outra forma.
- **O registro:** aperte **Abrir o registro**. Ele guarda os nomes dos documentos impressos, então leia antes de mandar para alguém.

Para remover tudo, aperte **Desinstalar**. Remova o scanner também nas Configurações e, se quiser a parte do scanner como era antes, desinstale o **WinUsb Device** no Gerenciador de Dispositivos.

### Problema conhecido: a máquina pode travar depois de reiniciar

Aconteceu uma vez, com a versão 0.1.3: depois que o notebook reiniciou, a máquina parou de responder pelo USB, na impressão e na digitalização, até ser desligada e ligada. A causa não está confirmada. Desde a versão 0.1.4, o programa evita um pedido que trava um modelo parecido, não pergunta o estado da impressora enquanto ela trabalha e tenta destravar uma máquina que não responde. Ainda não está confirmado se isso resolve.

## O que foi testado

Em um notebook com Windows 11 ARM64 e uma SCX-3200, em dezembro de 2026:

| Parte | Versão | Resultado |
|---|---|---|
| Página de teste por USB | 0.1.0 | Saiu certa |
| Digitalização em cores a 150 dpi | 0.1.1 | Certa |
| Windows aceitar a impressora | 0.1.2 | Adicionada, com o Microsoft IPP Class Driver |
| Scanner como dispositivo do Windows | 0.1.3 | Adicionado, com o driver eSCL do próprio Windows |
| Uso no dia a dia | 0.1.3 ou 0.1.4 | O dono diz que funciona bem |
| Janela com botões | 0.3.0 | O dono diz que funciona |

Sem a máquina:

| Parte | Como | Resultado |
|---|---|---|
| Dados da impressora | Comparados com os do SpliX em 14 tamanhos de papel | Iguais, byte a byte |
| Impressora IPP | ipptool do CUPS e um PDF impresso pelo CUPS sem driver | Teste IPP/1.1 sem falhas. O teste IPP Everywhere não passa por completo |
| Protocolo do scanner | SANE e este programa contra o mesmo scanner simulado | Imagens iguais, em cores a 75 dpi |
| Janela | Wine no Linux: todos os textos, o diagnóstico e uma digitalização com o scanner simulado | Funciona. A instalação não foi tentada nele |
| Scanner de rede | Achado e usado pelo sane-airscan do Linux, com o scanner simulado | Funciona |

**Não testado na máquina real:** a própria versão 0.3.1, que só troca o botão de idioma da 0.3.0 por uma lista; reiniciar com a 0.1.4 ou mais nova; um trabalho esperando a máquina ser ligada; destravar uma máquina travada; o desinstalador; digitalizar em outras resoluções, em cinza ou em preto e branco; papel diferente de A4; envelopes; NAPS2.

## Comandos

Abra um terminal na pasta **terminal**. Cada comando existe em português e em inglês, e o nome usado define o idioma da resposta.

| Português | Inglês | O que faz |
|---|---|---|
| `instalar` | `install` | Instala o programa e a impressora e anuncia o scanner |
| `desinstalar` | `uninstall` | Desfaz isso |
| `diagnostico` | `diagnose` | Mostra o que o Windows vê da máquina |
| `ajustar-scanner` | `fix-scanner` | Grava um valor do registro de que o WinUSB precisa |
| `teste` | `test` | Imprime a página de teste |
| `imprimir [-papel A4] ARQ` | `print [-paper A4] FILE` | Imprime um arquivo JPEG, PNG ou PWG raster |
| `digitalizar [-dpi 300] [-modo color\|gray\|lineart] ARQ` | `scan [-dpi 300] [-mode ...] FILE` | Digitaliza para um arquivo .pdf, .jpg ou .png |
| `servir` | `serve` | Liga a impressora, o scanner e a página |
| `conferir ARQ.prn` | `check FILE.prn` | Lê de volta um arquivo feito com `teste -para DIR` |

Exemplo: `.\scx3200.exe digitalizar -dpi 150 pagina.pdf`

## Como funciona

```
programas do Windows
  | Microsoft IPP Class Driver
  v
scx3200, 127.0.0.1:631 -> 600 dpi, 1 bit -> QPDL -> usbprint.sys -> impressora

digitalização do Windows
  | driver eSCL da Microsoft, que acha o scanner por mDNS
  v
scx3200, porta 8632 -> protocolo de scanner da Samsung -> winusb.sys -> scanner
```

É um programa só, em Go, em uma versão com janela e uma para o terminal, que roda na sua conta de usuário e liga quando você entra no Windows. Ele não instala nenhum driver de kernel: o `usbprint.sys` e o `winusb.sys` já vêm no Windows. A porta 631 só atende este computador. A porta 8632 também abre no endereço de rede, porque é por ele que o Windows chega a um scanner anunciado, mas a regra de firewall e o próprio programa recusam os outros aparelhos.

## Compilar

Com o Go 1.26 ou mais novo: `./build.sh` cria os dois programas em `dist/`, `./package.sh` cria o zip, e `go test ./...` roda os testes.

## Licença e créditos

GPL versão 2, veja [LICENSE](LICENSE). O código é derivado de:

- **[SpliX](https://github.com/OpenPrinting/splix)**, (C) 2006-2008 Aurélien Croc e colaboradores, GPL v2: a linguagem QPDL da impressora e a compressão dela.
- **[SANE](https://gitlab.com/sane-project/backends)**, backend xerox_mfp, (C) 2008-2016 ABC, (C) 2010 Alexander Kuznetsov, GPL v2 ou posterior com a exceção do SANE: o protocolo do scanner.

O [AirSane](https://github.com/SimulPiscator/AirSane) mostrou o que o Windows espera de um scanner de rede; nenhum código dele é usado. `golang.org/x/sys` e `golang.org/x/net` têm licença BSD.

Samsung e SCX são marcas dos seus donos, citadas aqui só para dizer para qual máquina isto serve.
