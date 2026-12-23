// The window's own words, in the language tend's settings name ([ui]
// language): English is the key, as in tend, and a missing translation
// shows English.
const pt = {
  'Terminal': 'Terminal', 'New terminal': 'Novo terminal', 'Editor': 'Editor', 'Inspector': 'Inspecionar',
  'Connecting to tend…': 'Conectando ao tend…',
  'The session ended': 'A sessão foi encerrada',
  'tend closed in this window. The session goes on in its server: reopen it here.': 'O tend foi fechado nesta janela. A sessão continua no servidor: abra de novo aqui.',
  'tend could not start': 'O tend não abriu',
  'Reopen': 'Abrir de novo', 'Try again': 'Tentar de novo',
  'connected': 'conectado', 'disconnected': 'desconectado', 'session': 'sessão',
  'No file open': 'Nenhum arquivo aberto',
  'Choose a file in tend\'s files panel, or open one with ⌘O.': 'Escolha um arquivo no painel de arquivos do tend, ou abra um com ⌘O.',
  'Choose a file in tend\'s files panel, or open one with Ctrl+O.': 'Escolha um arquivo no painel de arquivos do tend, ou abra um com Ctrl+O.',
  'Save': 'Salvar', 'Saved': 'Salvo', 'Reload': 'Recarregar', 'Overwrite': 'Sobrescrever', 'Cancel': 'Cancelar', 'Close': 'Fechar', 'Don\'t save': 'Não salvar',
  'Changed on disk': 'Mudou no disco',
  'was changed on disk since you opened it — by an agent, most likely. Overwrite it with yours, or reload what is there?': 'mudou no disco desde que você abriu — provavelmente por um agente. Sobrescrever com o seu, ou recarregar o que está lá?',
  'has changes not saved. Close it anyway?': 'tem mudanças não salvas. Fechar assim mesmo?',
  'Not saved': 'Não salvo',
  'Could not open': 'Não deu para abrir', 'Could not save': 'Não deu para salvar',
  'Source': 'Código', 'Preview': 'Visualizar', 'Table': 'Tabela', 'Document': 'Documento',
  'Fit': 'Ajustar', 'Actual size': 'Tamanho real', 'Zoom in': 'Aumentar', 'Zoom out': 'Diminuir',
  'rows': 'linhas', 'columns': 'colunas', 'pages': 'páginas', 'page': 'página',
  'Binary file': 'Arquivo binário', 'first bytes': 'primeiros bytes',
  'spelling': 'ortografia', 'Spelling': 'Ortografia', 'Add to dictionary': 'Adicionar ao dicionário', 'Change to': 'Trocar por',
  'is not in the dictionary': 'não está no dicionário', 'loading dictionaries…': 'carregando dicionários…', 'spelling off': 'ortografia desligada',
  'Ln': 'Ln', 'Col': 'Col',
  'Console': 'Console', 'Network': 'Rede', 'Elements': 'Elementos', 'Logs': 'Logs',
  'Port': 'Porta', 'Connect': 'Conectar', 'Disconnect': 'Desconectar', 'Open browser': 'Abrir navegador', 'Refresh': 'Atualizar',
  'Choose what to inspect': 'Escolha o que inspecionar', 'nothing to inspect': 'nada para inspecionar',
  'Clear': 'Limpar', 'Filter': 'Filtrar', 'Errors': 'Erros', 'Warnings': 'Avisos', 'Info': 'Info', 'Verbose': 'Detalhes', 'Preserve log': 'Manter ao recarregar',
  'All': 'Tudo', 'Docs': 'Docs', 'Images': 'Imagens', 'Media': 'Mídia', 'Fonts': 'Fontes', 'Other': 'Outros',
  'Name': 'Nome', 'Method': 'Método', 'Status': 'Status', 'Type': 'Tipo', 'Size': 'Tamanho', 'Time': 'Tempo',
  'Headers': 'Cabeçalhos', 'Response': 'Resposta', 'Payload': 'Envio', 'General': 'Geral',
  'Request headers': 'Cabeçalhos do pedido', 'Response headers': 'Cabeçalhos da resposta',
  'Pick an element': 'Escolher um elemento', 'Attributes': 'Atributos', 'Computed style': 'Estilo calculado', 'Box': 'Caixa',
  'Command': 'Comando', 'Folder': 'Pasta', 'Run': 'Rodar', 'Stop': 'Parar', 'exited with': 'terminou com', 'started': 'iniciado',
  'No response body': 'Sem corpo de resposta', 'failed': 'falhou', 'pending': 'esperando',
  'inspect-hint-web': 'Para um site: clique em <b>Abrir navegador</b>, que abre o Chrome (ou Edge, Brave, Chromium) pronto para ser inspecionado, e escolha a página na lista. Um navegador já aberto com <code>--remote-debugging-port=9222</code> também aparece.',
  'inspect-hint-app': 'Para um programa de computador: um app <b>Electron</b> abre com <code>--remote-debugging-port=9223</code>; um app com <b>WebView2</b> (Windows, Tauri) com a variável <code>WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9223</code>. Ponha a porta acima e clique em <b>Conectar</b>.',
  'inspect-hint-logs': 'Qualquer outro programa: na aba <b>Logs</b>, rode o comando dele (<code>npm run dev</code>, <code>go run .</code>, <code>python app.py</code>) e veja a saída com erros em vermelho e avisos em amarelo.',
  'logs-hint': 'Rode um comando — o seu servidor, o seu app — e a saída aparece aqui, com erros e avisos marcados. Roda onde o tend roda, na pasta que você escolher.',
  'Open file…': 'Abrir arquivo…', 'opened by the agent': 'aberto pelo agente', 'changed': 'alterado',
  'Expression': 'Expressão',
  'New space': 'Novo espaço', 'Side bar': 'Barra lateral', 'Agent': 'Agente', 'Files': 'Arquivos', 'Spaces': 'Espaços', 'SPACES': 'ESPAÇOS', 'SSH': 'SSH', 'Send files to the folder picked': 'Enviar arquivos para a pasta escolhida', 'Download': 'Baixar', 'No saved connection for this space.': 'Nenhuma conexão salva para este espaço.', 'Connecting…': 'Conectando…', 'connecting to': 'conectando a', 'The other machine did not answer.': 'A outra máquina não respondeu.', 'Empty folder': 'Pasta vazia', 'downloading': 'baixando', 'sending': 'enviando', 'Sent to': 'Enviado para', 'Saved in': 'Salvo em', 'click again to connect': 'clique de novo para conectar', 'connected': 'conectado', 'Other ssh spaces': 'Outros espaços de ssh', 'Close space': 'Fechar espaço', 'No saved connections. Add one in tend in the terminal (the SSH list).': 'Nenhuma conexão salva. Adicione no tend do terminal (a lista SSH).', 'The files of this space are on the other machine.': 'Os arquivos deste espaço estão na outra máquina.',
  'Collapse all': 'Recolher tudo', 'No folder for this space': 'Este espaço não tem pasta', 'No spaces yet': 'Nenhum espaço ainda',
  'working': 'trabalhando', 'waiting for you': 'esperando você', 'idle': 'parado', 'done': 'terminou', 'blocked': 'esperando você',
  'pane': 'painel', 'tab': 'aba', 'Nothing runs in this tab.': 'Nada roda nesta aba.', 'This space is on another machine, over ssh: open it in tend in the terminal.': 'Este espaço está em outra máquina, por ssh: abra-o no tend do terminal.', 'Log': 'Log', 'Hide': 'Esconder',
  'No terminal in this tab. + opens one.': 'Nenhum terminal nesta aba. O + abre um.',
  'No pane in this tab to open a terminal beside.': 'Esta aba não tem painel para abrir um terminal ao lado.',
  'Reconnecting…': 'Reconectando…',
  'tend\'s server went away for a moment — an update, most likely. The window comes back by itself.': 'O servidor do tend saiu por um instante — provavelmente uma atualização. A janela volta sozinha.',
  'The window lost the session. It goes on in its server: reopen it here.': 'A janela perdeu a sessão. Ela continua no servidor: abra de novo aqui.',
  'Choose a file on the left, or open one with ⌘O.': 'Escolha um arquivo à esquerda, ou abra um com ⌘O.',
  'Choose a file on the left, or open one with Ctrl+O.': 'Escolha um arquivo à esquerda, ou abra um com Ctrl+O.',
}

let lang = 'en'
export function setLanguage(l) { lang = (l === 'pt-BR') ? 'pt-BR' : 'en' }
export function language() { return lang }
export function t(s) { return lang === 'pt-BR' ? (pt[s] ?? s) : (s.startsWith('inspect-hint') || s === 'logs-hint' ? en[s] : s) }

const en = {
  'inspect-hint-web': 'For a website: click <b>Open browser</b>, which opens Chrome (or Edge, Brave, Chromium) ready to be inspected, and pick the page in the list. A browser already started with <code>--remote-debugging-port=9222</code> shows up too.',
  'inspect-hint-app': 'For a desktop program: an <b>Electron</b> app started with <code>--remote-debugging-port=9223</code>; a <b>WebView2</b> app (Windows, Tauri) with <code>WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9223</code>. Put the port above and click <b>Connect</b>.',
  'inspect-hint-logs': 'Any other program: in the <b>Logs</b> tab, run its command (<code>npm run dev</code>, <code>go run .</code>, <code>python app.py</code>) and read its output with errors in red and warnings in yellow.',
  'logs-hint': 'Run a command — your server, your app — and its output shows here, errors and warnings marked. It runs where tend runs, in the folder you choose.',
}

export function applyStatic(root = document) {
  root.querySelectorAll('[data-i18n]').forEach(el => { el.textContent = t(el.dataset.i18n) })
  root.querySelectorAll('[data-i18n-title]').forEach(el => { el.title = t(el.dataset.i18nTitle) })
}
