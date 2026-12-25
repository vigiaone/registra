package main

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"
)

const langCookie = "updates-lang"

// translations holds every text the pages show, in pt and en. A key missing in one
// language fails TestTextsInBothLanguages.
var translations = map[string]map[string]string{
	"pt": {
		"title":            "registra",
		"meta_description": "Registro de versões dos serviços da bolha e do gcn: o que foi atualizado, quando e por quê.",
		"feed_title":       "registra.bolha.io: atualizações da bolha",
		"kicker":           "bolha.io · registro de versões",
		"hero_a":           "O que mudou",
		"hero_b":           "na bolha",
		"uses":             "Usa",
		"lede":             "Cada atualização dos serviços da bolha e do gcn, com a versão antiga, a nova e o motivo.",
		"lede_post":        "O mesmo registro sai na conta @atualizacoes do bolha.us.",
		"nav_rounds":       "Rodadas",
		"nav_search":       "Pesquisa",
		"search_a":         "Pesquisar",
		"search_b":         "no histórico",
		"search_lede":      "Procure por app, versão ou palavra das notas. Todas as palavras precisam aparecer.",
		"search_q":         "Palavras",
		"search_q_hint":    "ex.: nginx 1.29, segurança, kernel…",
		"search_app":       "App",
		"search_app_hint":  "o identificador, ex.: mastodon…",
		"search_family":    "Família",
		"search_any":       "todas",
		"search_from":      "De",
		"search_to":        "Até",
		"search_sec":       "só correções de segurança",
		"search_go":        "Pesquisar",
		"search_found":     "resultados",
		"search_none":      "Nada encontrado. Tente menos palavras ou um período maior.",
		"search_bad":       "Pesquisa inválida: até 100 caracteres e 6 palavras, datas no formato do calendário e a data inicial antes da final.",
		"nav_apps":         "Apps",
		"nav_drafts":       "Rascunhos",
		"source":           "código",
		"part_of":          "parte da",
		"part_of_gcn":      "parte do",
		"signed_in_as":     "entrou como",
		"sign_out":         "sair",
		"sign_in":          "entrar",
		"home":             "Início",
		"notes":            "Novidades",
		"api_lede":         "As rodadas de atualização publicadas e a busca, em JSON, para scripts e agentes. Ler é público: não precisa de token.",
		"api_rule":         "Ler não pede token. Rascunhos (drafts:write) só com token criado na linha de comando: registra token add <nome> --scope drafts:write.",
		"api_scope_drafts": "cria rascunhos e muda ou descarta os próprios (só pela linha de comando)",
		"api_ex_search":    "Buscar nas rodadas publicadas",
		"api_ex_draft":     "Mandar um rascunho",
		"api_from_vault":   "do cofre",
		"notes_lede":       "O que mudou em cada versão do próprio registra.",

		"fam_bolha":       "bolha",
		"fam_gcn":         "gcn",
		"fam_both":        "bolha + gcn",
		"level_patch":     "patch",
		"level_minor":     "minor",
		"level_major":     "major",
		"level_rebuild":   "rebuild",
		"level_auto":      "automático",
		"security":        "segurança",
		"upstream_notes":  "notas do projeto",
		"legend":          "O que as etiquetas querem dizer",
		"legend_family":   "De quem é o serviço: bolha é da comunidade (domínios bolha.*), gcn é do Guto (gutocarvalho.net, gcn.sh), e bolha + gcn vale para os dois.",
		"legend_level":    "O tamanho do salto de versão: patch corrige, minor traz novidades, major pode mudar como funciona, rebuild é a mesma versão reconstruída.",
		"legend_security": "A atualização corrige uma falha de segurança.",

		"stat_week":     "itens em 7 dias",
		"stat_security": "de segurança em 30 dias",
		"stat_rounds":   "rodadas publicadas",
		"filter":        "Filtrar",
		"filter_all":    "Tudo",
		"empty":         "Nada por aqui ainda.",
		"newer":         "mais novas",
		"older":         "mais antigas",
		"mastodon_post": "post na @atualizacoes",
		"round":         "Rodada",
		"items":         "itens",
		"item":          "Item",

		"apps_a":          "Cada serviço,",
		"apps_b":          "versão a versão",
		"apps_lede":       "A última versão publicada de cada app e quantas vezes ele foi atualizado.",
		"col_app":         "App",
		"col_version":     "Versão",
		"col_when":        "Quando",
		"col_count":       "Atualizações",
		"history_of":      "Histórico de",
		"versions_listed": "atualizações registradas.",

		"drafts_a":                "Rodadas",
		"drafts_b":                "esperando",
		"drafts_lede":             "Rascunhos enviados por quem fez os upgrades. Confira a prévia e publique no site e na @atualizacoes.",
		"drafts_lede_site":        "Rascunhos enviados por quem fez os upgrades. Confira e publique no site.",
		"new_round":               "Nova rodada",
		"no_drafts":               "Nenhum rascunho esperando.",
		"status_draft":            "rascunho",
		"status_publishing":       "postagem interrompida",
		"status_published":        "publicada",
		"status_discarded":        "descartada",
		"status_retracted":        "retirada",
		"recent_published":        "Publicadas recentemente",
		"recent_help":             "Abra uma rodada para retirá-la, caso tenha saído com erro.",
		"retract_title":           "Retirar publicação",
		"retract_help":            "Tira a rodada do site e do feed e apaga o post da @atualizacoes. Não dá para desfazer: para corrigir, mande uma rodada nova.",
		"retract_help_imported":   "Tira a rodada do site e do feed. O post antigo é de outra conta e fica no Mastodon.",
		"retract_reason":          "Motivo",
		"retract_confirm_label":   "Confirmo que quero retirar esta rodada",
		"retract":                 "Retirar publicação",
		"retracted_info":          "Retirada por",
		"msg_retracted":           "Rodada retirada: saiu do site e o post foi apagado.",
		"msg_retracted_site":      "Rodada retirada do site. Não havia post desta rodada para apagar.",
		"msg_retract_confirm":     "Para retirar, escreva o motivo (uma linha, de 3 a 200 caracteres) e marque a confirmação. Nada foi feito.",
		"msg_retract_failed":      "Não foi possível apagar o post no Mastodon. Nada mudou; tente de novo.",
		"msg_retract_posting_off": "A postagem está desligada, então o post não pode ser apagado. Nada mudou.",
		"msg_not_published":       "Esta rodada não está publicada.",
		"last_error":              "A última tentativa de postar falhou",
		"sent_by":                 "enviado por",
		"preview":                 "Prévia do post na @atualizacoes",
		"preview_off":             "Prévia do post (a postagem está desligada)",
		"publish_both":            "Publicar no site e no Mastodon",
		"retry_post":              "Tentar postar de novo",
		"publish_site":            "Publicar só no site",
		"discard":                 "Descartar rascunho",
		"posting_off":             "A postagem no Mastodon está desligada (sem token): dá para publicar só no site.",
		"edit_lede":               "Preencha os itens e crie o rascunho. Publicar vem depois.",
		"items_title":             "Itens",
		"in_post":                 "No post e no site",
		"site_only":               "Só no site",
		"round_note":              "Nota da rodada",
		"round_note_help":         "opcional, aparece só no site",
		"in_pt":                   "Em português",
		"in_en":                   "Em inglês",
		"note_pt":                 "Nota em português",
		"optional":                "opcional",
		"note_fallback":           "Vazia: o site usa a nota em português",
		"name_hint":               "Comece a digitar o serviço…",
		"security_fix":            "Corrige falha de segurança",
		"cofre_hint":              "Cofres não levam endereço.",
		"new_item":                "Item novo",
		"add_item":                "Adicionar item",
		"remove_item":             "Remover item",
		"will_remove":             "será removido ao salvar",
		"undo":                    "Desfazer",
		"close":                   "Fechar",
		"open_all":                "Abrir todos",
		"close_all":               "Fechar todos",
		"saved_state":             "Tudo salvo",
		"new_state":               "Rascunho ainda não criado",
		"dirty_state":             "Alterações não salvas. Salve para publicar.",
		"save_first":              "A prévia mostra o que está salvo. Salve antes de publicar.",
		"empty_preview":           "A prévia aparece quando o primeiro item tiver nome.",
		"chars":                   "caracteres",
		"max_items_hint":          "Uma rodada leva no máximo 40 itens.",
		"field_security":          "Segurança",
		"seg_bolha":               "bolha",
		"seg_gcn":                 "gcn",
		"seg_both":                "ambas",
		"create_draft":            "Criar rascunho",
		"save":                    "Salvar rascunho",
		"fix_these":               "Corrija antes de salvar:",

		"msg_saved":       "Rascunho salvo.",
		"msg_created":     "Rascunho criado.",
		"msg_post_failed": "O Mastodon não aceitou o post. Nada foi publicado; veja o motivo abaixo e tente de novo.",
		"msg_changed":     "A rodada mudou desde que você abriu a página. Confira a prévia nova e publique de novo.",
		"msg_busy":        "Outra mudança nesta rodada está em andamento. Espere um pouco e tente de novo.",
		"msg_not_draft":   "Esta rodada não é mais um rascunho.",
		"msg_posting_off": "A postagem no Mastodon está desligada.",
		"msg_too_long":    "O post passa do limite de caracteres do bolha.us. Divida a rodada.",

		"field_items":     "itens",
		"field_note":      "Nota",
		"field_note_en":   "Nota em inglês",
		"field_app":       "App (identificador)",
		"field_name":      "Nome",
		"field_component": "Parte",
		"field_family":    "Família",
		"field_from":      "De",
		"field_to":        "Para",
		"field_level":     "Nível",
		"field_url":       "Endereço",
		"field_upstream":  "Notas do projeto",
		"err_required":    "obrigatório",
		"err_too_long":    "longo demais",
		"err_invalid":     "formato inválido",
		"err_cofre_url":   "cofre não leva endereço",
		"err_too_many":    "itens demais (máximo 40)",
		"err_empty":       "a rodada precisa de pelo menos um item",

		"error_title":   "Algo deu errado",
		"error_404":     "Página não encontrada.",
		"error_500":     "Erro interno. Tente de novo em instantes.",
		"error_other":   "Não foi possível atender o pedido.",
		"auth_expired":  "O login demorou demais ou foi interrompido. Tente entrar de novo.",
		"auth_denied":   "O login foi cancelado no bolha.us.",
		"auth_upstream": "O bolha.us não respondeu como esperado. Tente de novo em instantes.",
		"auth_role":     "Sua conta não tem acesso a esta página.",
		"auth_form":     "O formulário expirou. Recarregue a página e tente de novo.",
		"auth_internal": "Erro interno. Tente de novo em instantes.",
	},
	"en": {
		"title":            "registra",
		"meta_description": "Release log of the bolha and gcn services: what was updated, when and why.",
		"feed_title":       "registra.bolha.io: bolha updates",
		"kicker":           "bolha.io · release log",
		"hero_a":           "What changed",
		"hero_b":           "in the bolha",
		"uses":             "Uses",
		"lede":             "Every update of the bolha and gcn services, with the old version, the new one and the reason.",
		"lede_post":        "The same log goes out on the @atualizacoes account on bolha.us.",
		"nav_rounds":       "Rounds",
		"nav_search":       "Search",
		"search_a":         "Search",
		"search_b":         "the history",
		"search_lede":      "Look for an app, a version or a word from the notes. Every word must appear.",
		"search_q":         "Words",
		"search_q_hint":    "e.g. nginx 1.29, security, kernel…",
		"search_app":       "App",
		"search_app_hint":  "its slug, e.g. mastodon…",
		"search_family":    "Family",
		"search_any":       "any",
		"search_from":      "From",
		"search_to":        "To",
		"search_sec":       "security fixes only",
		"search_go":        "Search",
		"search_found":     "results",
		"search_none":      "Nothing found. Try fewer words or a longer period.",
		"search_bad":       "Invalid search: up to 100 characters and 6 words, calendar dates, and the start before the end.",
		"nav_apps":         "Apps",
		"nav_drafts":       "Drafts",
		"source":           "source code",
		"part_of":          "part of",
		"part_of_gcn":      "part of",
		"signed_in_as":     "signed in as",
		"sign_out":         "sign out",
		"sign_in":          "sign in",
		"home":             "Home",
		"notes":            "Release notes",
		"api_lede":         "The published update rounds and the search, in JSON, for scripts and agents. Reading is public: no token needed.",
		"api_rule":         "Reading needs no token. Drafts (drafts:write) only with a token made on the command line: registra token add <name> --scope drafts:write.",
		"api_scope_drafts": "makes drafts and changes or discards its own (command line only)",
		"api_ex_search":    "Search the published rounds",
		"api_ex_draft":     "Send a draft",
		"api_from_vault":   "from the vault",
		"notes_lede":       "What changed in each version of registra itself.",

		"fam_bolha":       "bolha",
		"fam_gcn":         "gcn",
		"fam_both":        "bolha + gcn",
		"level_patch":     "patch",
		"level_minor":     "minor",
		"level_major":     "major",
		"level_rebuild":   "rebuild",
		"level_auto":      "automatic",
		"security":        "security",
		"upstream_notes":  "project's notes",
		"legend":          "What the labels mean",
		"legend_family":   "Whose service it is: bolha belongs to the community (bolha.* domains), gcn to Guto (gutocarvalho.net, gcn.sh), and bolha + gcn is both.",
		"legend_level":    "The size of the version jump: patch fixes, minor adds features, major may change how it works, rebuild is the same version built again.",
		"legend_security": "The update fixes a security flaw.",

		"stat_week":     "items in 7 days",
		"stat_security": "security fixes in 30 days",
		"stat_rounds":   "published rounds",
		"filter":        "Filter",
		"filter_all":    "All",
		"empty":         "Nothing here yet.",
		"newer":         "newer",
		"older":         "older",
		"mastodon_post": "post on @atualizacoes",
		"round":         "Round",
		"items":         "items",
		"item":          "Item",

		"apps_a":          "Every service,",
		"apps_b":          "version by version",
		"apps_lede":       "The latest published version of each app and how many times it was updated.",
		"col_app":         "App",
		"col_version":     "Version",
		"col_when":        "When",
		"col_count":       "Updates",
		"history_of":      "History of",
		"versions_listed": "updates on record.",

		"drafts_a":                "Rounds",
		"drafts_b":                "waiting",
		"drafts_lede":             "Drafts sent by whoever did the upgrades. Check the preview and publish to the site and to @atualizacoes.",
		"drafts_lede_site":        "Drafts sent by whoever did the upgrades. Check them and publish to the site.",
		"new_round":               "New round",
		"no_drafts":               "No drafts waiting.",
		"status_draft":            "draft",
		"status_publishing":       "post interrupted",
		"status_published":        "published",
		"status_discarded":        "discarded",
		"status_retracted":        "retracted",
		"recent_published":        "Recently published",
		"recent_help":             "Open a round to retract it if it went out wrong.",
		"retract_title":           "Retract",
		"retract_help":            "Takes the round off the site and the feed and deletes the @atualizacoes post. It cannot be undone: to fix it, send a new round.",
		"retract_help_imported":   "Takes the round off the site and the feed. The old post belongs to another account and stays on Mastodon.",
		"retract_reason":          "Reason",
		"retract_confirm_label":   "I confirm I want to retract this round",
		"retract":                 "Retract",
		"retracted_info":          "Retracted by",
		"msg_retracted":           "Round retracted: it left the site and the post was deleted.",
		"msg_retracted_site":      "Round retracted from the site. There was no post of this round to delete.",
		"msg_retract_confirm":     "To retract, write the reason (one line, 3 to 200 characters) and tick the confirmation. Nothing was done.",
		"msg_retract_failed":      "Could not delete the post on Mastodon. Nothing changed; try again.",
		"msg_retract_posting_off": "Posting is off, so the post cannot be deleted. Nothing changed.",
		"msg_not_published":       "This round is not published.",
		"last_error":              "The last post attempt failed",
		"sent_by":                 "sent by",
		"preview":                 "Preview of the post on @atualizacoes",
		"preview_off":             "Preview of the post (posting is off)",
		"publish_both":            "Publish to the site and Mastodon",
		"retry_post":              "Try posting again",
		"publish_site":            "Publish to the site only",
		"discard":                 "Discard draft",
		"posting_off":             "Posting to Mastodon is off (no token): you can publish to the site only.",
		"edit_lede":               "Fill in the items and create the draft. Publishing comes later.",
		"items_title":             "Items",
		"in_post":                 "In the post and on the site",
		"site_only":               "On the site only",
		"round_note":              "Note of the round",
		"round_note_help":         "optional, shown on the site only",
		"in_pt":                   "In Portuguese",
		"in_en":                   "In English",
		"note_pt":                 "Note in Portuguese",
		"optional":                "optional",
		"note_fallback":           "Empty: the site uses the Portuguese note",
		"name_hint":               "Start typing the service…",
		"security_fix":            "Fixes a security flaw",
		"cofre_hint":              "Vaults never get an address.",
		"new_item":                "New item",
		"add_item":                "Add item",
		"remove_item":             "Remove item",
		"will_remove":             "will be removed on save",
		"undo":                    "Undo",
		"close":                   "Close",
		"open_all":                "Open all",
		"close_all":               "Close all",
		"saved_state":             "All saved",
		"new_state":               "Draft not created yet",
		"dirty_state":             "Unsaved changes. Save to publish.",
		"save_first":              "The preview shows what is saved. Save before publishing.",
		"empty_preview":           "The preview shows up once the first item has a name.",
		"chars":                   "characters",
		"max_items_hint":          "A round takes at most 40 items.",
		"field_security":          "Security",
		"seg_bolha":               "bolha",
		"seg_gcn":                 "gcn",
		"seg_both":                "both",
		"create_draft":            "Create draft",
		"save":                    "Save draft",
		"fix_these":               "Fix these before saving:",

		"msg_saved":       "Draft saved.",
		"msg_created":     "Draft created.",
		"msg_post_failed": "Mastodon did not accept the post. Nothing was published; see why below and try again.",
		"msg_changed":     "The round changed since you opened the page. Check the new preview and publish again.",
		"msg_busy":        "Another change to this round is running. Wait a moment and try again.",
		"msg_not_draft":   "This round is no longer a draft.",
		"msg_posting_off": "Posting to Mastodon is off.",
		"msg_too_long":    "The post is over bolha.us's character limit. Split the round.",

		"field_items":     "items",
		"field_note":      "Note",
		"field_note_en":   "Note in English",
		"field_app":       "App (identifier)",
		"field_name":      "Name",
		"field_component": "Part",
		"field_family":    "Family",
		"field_from":      "From",
		"field_to":        "To",
		"field_level":     "Level",
		"field_url":       "Address",
		"field_upstream":  "Project's notes",
		"err_required":    "required",
		"err_too_long":    "too long",
		"err_invalid":     "invalid format",
		"err_cofre_url":   "a vault gets no address",
		"err_too_many":    "too many items (40 at most)",
		"err_empty":       "a round needs at least one item",

		"error_title":   "Something went wrong",
		"error_404":     "Page not found.",
		"error_500":     "Internal error. Try again in a moment.",
		"error_other":   "The request could not be served.",
		"auth_expired":  "The sign-in took too long or was interrupted. Try signing in again.",
		"auth_denied":   "The sign-in was cancelled on bolha.us.",
		"auth_upstream": "bolha.us did not answer as expected. Try again in a moment.",
		"auth_role":     "Your account has no access to this page.",
		"auth_form":     "The form expired. Reload the page and try again.",
		"auth_internal": "Internal error. Try again in a moment.",
	},
}

// language picks pt or en: ?lang= (remembered in a cookie), then the cookie, then
// the browser's Accept-Language, then REGISTRA_LANG.
func (s *server) language(w http.ResponseWriter, r *http.Request) string {
	if l := r.URL.Query().Get("lang"); translations[l] != nil {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: l, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}) // served over HTTPS behind the proxy
		return l
	}
	if c, err := r.Cookie(langCookie); err == nil && translations[c.Value] != nil {
		return c.Value
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if base := strings.SplitN(tag, "-", 2)[0]; translations[base] != nil {
			return base
		}
	}
	return s.cfg.lang
}

var monthsPT = [12]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}
var weekdaysPT = [7]string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}

// funcs are the helpers the templates use. Dates are shown in America/Sao_Paulo.
var funcs = template.FuncMap{
	"date": func(t time.Time, lang string) string {
		if t.IsZero() {
			return ""
		}
		t = t.In(saoPaulo)
		if lang == "pt" {
			return fmt.Sprintf("%d %s %d", t.Day(), monthsPT[t.Month()-1], t.Year())
		}
		return t.Format("Jan 2, 2006")
	},
	"weekday": func(t time.Time, lang string) string {
		t = t.In(saoPaulo)
		if lang == "pt" {
			return weekdaysPT[t.Weekday()]
		}
		return t.Weekday().String()
	},
	"clock": func(t time.Time) string { return t.In(saoPaulo).Format("15:04") },
	"pick":  pick,
	"add":   func(a, b int) int { return a + b },
	"dict": func(kv ...any) (map[string]any, error) {
		if len(kv)%2 != 0 {
			return nil, fmt.Errorf("dict: odd number of arguments")
		}
		m := make(map[string]any, len(kv)/2)
		for i := 0; i < len(kv); i += 2 {
			k, ok := kv[i].(string)
			if !ok {
				return nil, fmt.Errorf("dict: key %v is not a string", kv[i])
			}
			m[k] = kv[i+1]
		}
		return m, nil
	},
	"errs_of": func(errs []errView) map[string]string { // the round's own errors, by field
		m := map[string]string{}
		for _, e := range errs {
			if e.Item == 0 {
				m[e.Field] = e.Code
			}
		}
		return m
	},
	"section_of": func(family string) string {
		for _, s := range sections {
			if s.family == family {
				return s.title
			}
		}
		return ""
	},
	"families_list": func() []string { return []string{"bolha", "gcn", "both"} },
	"levels_list":   func() []string { return []string{"patch", "minor", "major", "rebuild"} },
}
