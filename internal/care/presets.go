package care

// Preset describes a ready-to-use aesthetic questionnaire template that a clinic can apply to a service.
type Preset struct {
	Key       string
	Name      string
	Summary   string
	Questions []Question
}

func yesNoAlertOptions() []Choice {
	return []Choice{
		{Value: "yes", Label: "Sim"},
		{Value: "no", Label: "Não"},
		{Value: "unknown", Label: "Não sabe"},
		{Value: "declined", Label: "Preferiu não responder"},
		{Value: "unreported", Label: "Não informado"},
	}
}

func symptomOptions(mainValue, mainLabel string) []Choice {
	return []Choice{
		{Value: mainValue, Label: mainLabel},
		{Value: "unknown", Label: "Não sabe"},
		{Value: "declined", Label: "Preferiu não responder"},
		{Value: "unreported", Label: "Não informado"},
	}
}

var builtInPresets = []Preset{
	{
		Key:     "facial",
		Name:    "Anamnese Facial",
		Summary: "Gestação, alergias, isotretinoína/ácidos, histórico dermatológico e objetivo facial.",
		Questions: []Question{
			{Key: "pregnancy", Label: "Gestante ou lactante?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "isotretinoin", Label: "Uso de isotretinoína ou ácidos nos últimos 6 meses?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "allergies", Label: "Alergias relatadas a cosméticos, ácidos ou anestésicos?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "skin_history", Label: "Histórico de herpes, dermatite, melasma ou queloide?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "sun_exposure", Label: "Exposição solar intensa ou uso recente de bronzeador?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "skincare", Label: "Rotina atual de cuidados faciais / produtos em uso", When: "reported", Options: symptomOptions("reported", "Rotina descrita")},
		},
	},
	{
		Key:     "corporal",
		Name:    "Anamnese Corporal",
		Summary: "Marca-passo, próteses metálicas, trombose, gestação e cirurgias recentes.",
		Questions: []Question{
			{Key: "pregnancy", Label: "Gestante ou lactante?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "pacemaker", Label: "Portadora de marca-passo ou dispositivo eletrônico?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "thrombosis", Label: "Histórico de trombose, alteração circulatória ou cardíaca?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "implants", Label: "Próteses metálicas ou cirurgias recentes?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "medications", Label: "Uso contínuo de medicamentos?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "restrictions", Label: "Outras contraindicações relatadas?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
		},
	},
	{
		Key:     "laser",
		Name:    "Depilação a Laser",
		Summary: "Fotossensibilidade, bronzeamento, isotretinoína, tatuagens e depilação prévia.",
		Questions: []Question{
			{Key: "pregnancy", Label: "Gestante?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "photosensitive", Label: "Uso de medicamentos fotossensíveis ou isotretinoína?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "tanned", Label: "Bronzeamento natural ou artificial nos últimos 15 dias?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "tattoos", Label: "Tatuagens, micropigmentação ou lesões na área?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "waxing", Label: "Depilação com cera ou pinça nas últimas 4 semanas?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "phototype", Label: "Observações sobre pele/pelo e sensibilidade", When: "reported", Options: symptomOptions("reported", "Descrição informada")},
		},
	},
	{
		Key:     "injectables",
		Name:    "Harmonização e Injetáveis",
		Summary: "Alergia a anestésicos, doenças autoimunes, anticoagulantes e procedimentos prévios.",
		Questions: []Question{
			{Key: "pregnancy", Label: "Gestante ou lactante?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "anesthetic_allergy", Label: "Alergia a lidocaína, anestésicos ou látex?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "anticoagulants", Label: "Uso de anticoagulantes ou distúrbio de coagulação?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "autoimmune", Label: "Doença autoimune ativa ou infecção no local?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "prior_fillers", Label: "Preenchedores, bioestimuladores ou toxina anteriores?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "herpes", Label: "Histórico de herpes labial ou facial?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
		},
	},
	{
		Key:     "brows_lashes",
		Name:    "Sobrancelha e Cílios",
		Summary: "Alergia a colas/henna/cianoacrilato, conjuntivite, blefarite e sensibilidade ocular.",
		Questions: []Question{
			{Key: "eye_infection", Label: "Infecção ocular recente (conjuntivite, terçol, blefarite)?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "adhesive_allergy", Label: "Alergia a henna, tintura, látex ou cianoacrilato?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "lenses", Label: "Usa lentes de contato ou fez cirurgia ocular recente?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "sensitivity", Label: "Sensibilidade cutânea ou uso de ácidos na região?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "expectation", Label: "Preferência de formato e cuidados habituais", When: "reported", Options: symptomOptions("reported", "Preferência descrita")},
		},
	},
	{
		Key:     "post_op",
		Name:    "Pós-operatório Estético",
		Summary: "Procedimento cirúrgico, liberação médica, sinais de alerta e medicamentos em uso.",
		Questions: []Question{
			{Key: "medical_clearance", Label: "Possui restrição médica ou pendência de liberação?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "alarm_signs", Label: "Febre, calor local intenso, secreção ou dor súbita?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityBlocker, AlertValues: []string{"yes"}},
			{Key: "medications", Label: "Analgésicos, antibióticos ou anticoagulantes em uso?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "drainage_history", Label: "Sessões anteriores ou intercorrências no pós-operatório?", When: "yes", Options: yesNoAlertOptions(), Severity: SeverityWarning, AlertValues: []string{"yes"}},
			{Key: "surgery_info", Label: "Tipo de cirurgia e data aproximada", When: "reported", Options: symptomOptions("reported", "Informação descrita")},
		},
	},
}

// Presets returns copies of the built-in aesthetic questionnaire presets.
func Presets() []Preset {
	out := make([]Preset, len(builtInPresets))
	for i, p := range builtInPresets {
		qs := make([]Question, len(p.Questions))
		for j, q := range p.Questions {
			opts := make([]Choice, len(q.Options))
			copy(opts, q.Options)
			var alerts []string
			if len(q.AlertValues) > 0 {
				alerts = make([]string, len(q.AlertValues))
				copy(alerts, q.AlertValues)
			}
			q.Options = opts
			q.AlertValues = alerts
			qs[j] = q
		}
		out[i] = Preset{Key: p.Key, Name: p.Name, Summary: p.Summary, Questions: qs}
	}
	return out
}

// PresetByKey returns a copy of the preset matching key.
func PresetByKey(key string) (Preset, bool) {
	for _, p := range Presets() {
		if p.Key == key {
			return p, true
		}
	}
	return Preset{}, false
}

