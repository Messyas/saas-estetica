package web

import (
	"net/http"

	"estetica/internal/clients"
	"estetica/internal/platform/fault"
)

// Portuguese presentation strings. Technical codes and operations remain in English.
var publicMessages = map[fault.Code]string{
	"CARE_ALREADY_ANSWERED":                "Esta visita já tem uma resposta para o caso. Abra o histórico para conferir.",
	"CARE_DRAFT_CONFLICT":                  "Este rascunho foi alterado ou encerrado. Confira a versão atual.",
	"CARE_QUEUE_BUSY":                      "A fila de imagens está cheia. Tente novamente em alguns minutos.",
	"CARE_INVALID_INPUT":                   "Confira os campos e arquivos do atendimento.",
	"CARE_VERSION_CONFLICT":                "O registro mudou. Volte à ficha e recarregue antes de salvar.",
	"CARE_ACTION_DENIED":                   "Seu acesso não permite esta ação.",
	"CARE_MEDIA_TOO_LARGE":                 "Arquivo acima do limite.",
	fault.CodeInvalidForm:                  "Dados do formulário inválidos.",
	fault.CodeInvalidCredentials:           "E-mail ou senha inválidos.",
	fault.CodeRateLimitExceeded:            "Muitas tentativas. Aguarde dez minutos.",
	fault.CodeInvalidSession:               "Sessão inválida ou expirada. Entre novamente.",
	fault.CodeInvalidFactor:                "Código inválido, expirado ou já utilizado.",
	fault.CodeMFAAlreadyEnabled:            "O segundo fator já está ativo.",
	fault.CodeMFANotEnabled:                "O segundo fator não está ativo.",
	fault.CodeMFAKeyUnavailable:            "O autenticador está temporariamente indisponível.",
	fault.CodePasswordPolicyViolation:      "Confira a nova senha e a confirmação. Evite senhas comuns.",
	fault.CodeOAuthNotConfigured:           "Login com Google indisponível.",
	fault.CodeOAuthCallbackInvalid:         "Login interrompido.",
	fault.CodeOAuthStateInvalid:            "Solicitação inválida ou expirada.",
	fault.CodeOAuthIdentityInvalid:         "Não foi possível confirmar a identidade do Google.",
	fault.CodeOAuthLinkDenied:              "Não foi possível vincular a conta do Google.",
	fault.CodeOAuthAccountNotLinked:        "Entre com senha e vincule sua conta do Google.",
	fault.CodeMailNotConfigured:            "E-mail local indisponível.",
	fault.CodeMailCodeInvalid:              "Código inválido ou expirado.",
	fault.CodeCrossOriginDenied:            "Solicitação de origem não permitida.",
	fault.CodeResourceNotFound:             "Página não encontrada.",
	fault.CodeMethodNotAllowed:             "Método não permitido.",
	fault.CodeClinicNotSelected:            "Nenhuma clínica ativa selecionada.",
	fault.CodeForbidden:                    "Você não tem permissão para realizar esta operação.",
	fault.CodeInvalidRole:                  "Selecione ao menos um papel válido.",
	fault.CodeInvalidTimezone:              "Fuso horário inválido.",
	fault.CodeLastOwnerProtected:           "A clínica precisa manter pelo menos uma proprietária ativa.",
	fault.CodeMembershipInactive:           "Seu vínculo com esta clínica não está ativo.",
	fault.CodeMFARequired:                  "A verificação em duas etapas é obrigatória para acessar esta área.",
	fault.CodeCursorExpired:                "A página expirou. Atualize a listagem.",
	fault.CodeInvalidCatalogItem:           "Confira o tipo, preço, duração e número de sessões do item.",
	fault.CodeInvalidCursor:                "Navegação de página inválida. Atualize a listagem.",
	fault.CodeInvalidMoney:                 "Valor monetário inválido.",
	fault.CodeInvalidPageSize:              "Tamanho de página inválido. Escolha 25, 50 ou 100.",
	fault.CodeInvalidPhone:                 "Telefone inválido. Informe de 8 a 15 dígitos com DDI/DDD.",
	fault.CodeInvalidSort:                  "Ordenação inválida.",
	fault.CodeNameRequired:                 "Informe o nome.",
	fault.CodeInactiveReference:            "Selecione cliente, profissional e serviço ativos desta clínica.",
	fault.CodeInvalidSchedule:              "Horário inválido. O término precisa ser posterior ao início.",
	fault.CodeInvalidTransition:            "Esta transição de status não é permitida no momento.",
	fault.CodeScheduleConflict:             "Já existe outro atendimento para esta profissional neste horário.",
	fault.CodeAdjustmentExceedsLimit:       "O valor do ajuste excede o saldo líquido permitido para esta venda.",
	fault.CodeVisitAlreadyDebited:          "Já foi descontada uma sessão para esta reserva.",
	fault.CodeInsufficientCredits:          "Não há sessões disponíveis neste pacote.",
	fault.CodeInvalidInstallments:          "Número de parcelas inválido. Escolha entre 1 e 24.",
	fault.CodePaymentExceedsBalance:        "O valor informado excede o saldo em aberto da parcela.",
	fault.CodePaymentChargeAlreadyActive:   "Já existe um link de pagamento ativo para este item. Cancele ou verifique o link atual antes de gerar outro.",
	fault.CodePaymentKeyInvalid:            "A chave PAYMENTS_KEY configurada no servidor é inválida.",
	fault.CodePaymentKeyUnavailable:        "A chave PAYMENTS_KEY não está configurada no servidor.",
	fault.CodePaymentProviderNotConfigured: "Configure um provedor em Pagamentos online antes de gerar links.",
	fault.CodePaymentProviderRejected:      "O provedor de pagamento recusou a solicitação. Confira sua InfiniteTag e API Key.",
	fault.CodePaymentProviderUnavailable:   "O provedor de pagamento está temporariamente indisponível. Tente novamente.",
	fault.CodePaymentSecretDecryptFailed:   "Não foi possível ler a chave salva. Salve sua API Key novamente.",
	fault.CodeSaleNotConfirmable:           "Esta venda não pode ser confirmada no estado atual.",
	fault.CodeSaleNotConfirmed:             "A venda precisa estar confirmada para registrar pagamentos ou ajustes.",
	fault.CodeIdempotencyConflict:          "Esta solicitação já foi registrada com dados diferentes. Atualize a página antes de tentar novamente.",
	fault.CodeClientNotEligible:            "Este cliente não é mais elegível para esta campanha.",
	fault.CodeInvalidCampaignState:         "Esta transição de estado da campanha não é permitida.",
	fault.CodeInvalidTemplateVariable:      "O modelo contém variável desconhecida ou obrigatória ausente.",
	fault.CodeMissingContactPhone:          "Cliente sem telefone internacional válido para WhatsApp.",
	fault.CodeTemplateTooLong:              "O texto do modelo ultrapassa o limite permitido.",
	fault.CodeAlertNotFound:                "Alerta não encontrado.",
	fault.CodeOutboxAmbiguous:              "Envio com resultado ambíguo. Revise manualmente antes de reenviar.",
}

func publicMessage(code fault.Code, status int) string {
	if message, ok := publicMessages[code]; ok {
		return message
	}
	if status >= 500 {
		return "Não foi possível concluir a operação. Tente novamente."
	}
	return http.StatusText(status)
}

const mailRequestMessage = "Se o e-mail estiver confirmado, consulte a caixa de testes. O código vale 15 minutos."
const mailVerifySubject = "Confirmar e-mail"
const mailResetSubject = "Alterar senha"
const mailCodePrefix = "Codigo valido por 15 minutos: "

func stateLabel(state string) string {
	switch state {
	case "scheduled":
		return "Agendado"
	case "confirmed":
		return "Confirmado"
	case "waiting":
		return "Aguardando"
	case "in_progress":
		return "Em atendimento"
	case "completed":
		return "Finalizado"
	case "cancelled":
		return "Cancelado"
	case "no_show":
		return "Não compareceu"
	case "rescheduled":
		return "Reagendado"
	default:
		return state
	}
}

func outboxStatusLabel(status string) string {
	switch status {
	case "queued":
		return "Na fila"
	case "accepted":
		return "Aceito"
	case "failed":
		return "Falhou"
	case "cancelled":
		return "Cancelado"
	case "unknown":
		return "Incerto"
	default:
		return "Indisponível"
	}
}

func outboxErrorLabel(code string) string {
	switch code {
	case "":
		return "Sem erro"
	case "missing_email":
		return "Sem e-mail cadastrado"
	case "stale_cutoff":
		return "Envio atrasado cancelado"
	case "max_attempts":
		return "Limite de tentativas atingido"
	case "transient_retry":
		return "Nova tentativa agendada"
	default:
		return "Falha no envio"
	}
}

func saleStatusLabel(status string) string {
	switch status {
	case "draft":
		return "Rascunho"
	case "confirmed":
		return "Confirmada"
	case "cancelled":
		return "Cancelada"
	default:
		return "Indisponível"
	}
}

func clientAdvFilterCount(f clients.TrackingFilter, sort string, limit int) int {
	n := 0
	if f.Contact != "" && f.Contact != "all" {
		n++
	}
	if f.ProfessionalID > 0 {
		n++
	}
	if sort != "" && sort != "recent" {
		n++
	}
	if limit > 0 && limit != 25 {
		n++
	}
	return n
}

func clientActivityLabel(activity string) string {
	switch activity {
	case "came":
		return "Compareceu"
	case "no_show":
		return "Faltou"
	case "came_without_buy":
		return "Veio e não comprou"
	case "bought_without_come":
		return "Comprou e não veio"
	case "no_buy":
		return "Sem compra"
	case "bought":
		return "Comprou"
	default:
		return "Atividade filtrada"
	}
}

func clientContactLabel(contact string) string {
	switch contact {
	case "no_contact":
		return "Sem contato"
	case "contacted":
		return "Contatado"
	default:
		return "Contato filtrado"
	}
}

func paymentStatusLabel(status string) string {
	switch status {
	case "paid":
		return "Quitada"
	case "partial":
		return "Parcial"
	case "overdue":
		return "Vencida"
	case "open":
		return "Em aberto"
	default:
		return "Indisponível"
	}
}

func paymentStatusState(status string) string {
	switch status {
	case "paid":
		return "confirmed"
	case "partial":
		return "waiting"
	case "overdue":
		return "cancelled"
	case "open":
		return "info"
	default:
		return ""
	}
}

func paymentMethodLabel(method string) string {
	switch method {
	case "pix":
		return "Pix"
	case "cash":
		return "Dinheiro"
	case "card":
		return "Cartão"
	case "credit_card":
		return "Cartão de crédito"
	case "debit_card":
		return "Cartão de débito"
	case "transfer":
		return "Transferência"
	case "other":
		return "Outro"
	default:
		return ""
	}
}
