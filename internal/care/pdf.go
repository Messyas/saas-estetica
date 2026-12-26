package care

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

// ExportInvitePDF builds an A4 signed PDF copy of a submitted remote intake invite
// containing clinic metadata, answers, red-flag summary, consent term, PNG signature,
// and canonical SHA-256 evidence trail (LGPD / CARE-09).
func (s Store) ExportInvitePDF(ctx context.Context, clinicID, actorID, clientID int64, inviteID string) ([]byte, string, error) {
	if err := s.requireClinicalActor(ctx, clinicID, actorID); err != nil {
		return nil, "", err
	}
	inviteID = strings.TrimSpace(inviteID)
	if clientID <= 0 || inviteID == "" {
		return nil, "", invalid()
	}

	var clinicName, clientName, serviceName, termBody, signerName, submittedLocal, clientIP, caseID string
	var submittedAt time.Time
	var ink, rawDef, rawAns, evDigest []byte
	var revision int
	err := s.DB.QueryRowContext(ctx, `SELECT k.name,c.name,r.service_name,r.term_body,r.signer_name,
 r.submitted_at,to_char(r.submitted_at AT TIME ZONE k.timezone,'DD/MM/YYYY HH24:MI'),
 r.client_ip,r.case_id,r.ink,m.revision,m.definition,r.answers,r.evidence_digest
 FROM care_intake_invites r
 JOIN clinics k ON k.id=r.clinic_id
 JOIN clients c ON c.clinic_id=r.clinic_id AND c.id=r.client_id
 JOIN care_questionnaires m ON m.id=r.model_id
 WHERE r.clinic_id=$1 AND r.client_id=$2 AND r.id=$3 AND r.status='submitted'`,
		clinicID, clientID, inviteID,
	).Scan(&clinicName, &clientName, &serviceName, &termBody, &signerName, &submittedAt, &submittedLocal, &clientIP, &caseID, &ink, &revision, &rawDef, &rawAns, &evDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", missing()
	}
	if err != nil {
		return nil, "", err
	}

	var sv Survey
	if err := sv.decode(rawDef); err != nil {
		return nil, "", err
	}
	var fields map[string]string
	if err := json.Unmarshal(rawAns, &fields); err != nil {
		return nil, "", err
	}
	if err := sv.bind(fields); err != nil {
		return nil, "", err
	}
	sv.Name = serviceName
	sv.When = submittedLocal
	alerts := extractAlerts(sv)

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 15)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.AddPage()

	pdf.SetFont("Arial", "B", 16)
	pdf.CellFormat(0, 8, tr("Ficha de Anamnese e Termo Assinado"), "", 1, "L", false, 0, "")
	pdf.SetFont("Arial", "", 10)
	pdf.SetTextColor(80, 80, 80)
	pdf.CellFormat(0, 5, tr(fmt.Sprintf("%s  |  Procedimento: %s (Rev. %d)", clinicName, serviceName, revision)), "", 1, "L", false, 0, "")
	pdf.CellFormat(0, 5, tr(fmt.Sprintf("Cliente: %s  |  Enviado em: %s", clientName, submittedLocal)), "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.Ln(4)

	if len(alerts) > 0 {
		pdf.SetFillColor(254, 242, 242)
		pdf.SetDrawColor(220, 38, 38)
		pdf.SetFont("Arial", "B", 10)
		pdf.CellFormat(0, 6, tr("Alertas clinicos e contraindicacoes relatadas"), "LTR", 1, "L", true, 0, "")
		pdf.SetFont("Arial", "", 9)
		for _, fl := range alerts {
			sev := "ATENCAO"
			if fl.Severity == SeverityBlocker {
				sev = "BLOQUEIO"
			}
			line := fmt.Sprintf("[%s] %s", sev, fl.Label)
			if fl.Detail != "" {
				line += " - " + fl.Detail
			}
			pdf.MultiCell(0, 5, tr(line), "LR", "L", true)
		}
		pdf.CellFormat(0, 2, "", "LBR", 1, "L", true, 0, "")
		pdf.SetDrawColor(0, 0, 0)
		pdf.Ln(4)
	}

	pdf.SetFont("Arial", "B", 12)
	pdf.CellFormat(0, 7, tr("Respostas do questionario"), "", 1, "L", false, 0, "")
	pdf.Ln(1)
	for _, q := range sv.Questions {
		pdf.SetFont("Arial", "B", 9.5)
		pdf.MultiCell(0, 5, tr(q.Label), "", "L", false)
		pdf.SetFont("Arial", "", 9.5)
		ans := q.Selection
		if q.Detail != "" {
			ans += " - " + q.Detail
		}
		pdf.MultiCell(0, 5, tr(ans), "", "L", false)
		pdf.Ln(1.5)
	}

	if strings.TrimSpace(termBody) != "" {
		pdf.Ln(3)
		pdf.SetFont("Arial", "B", 12)
		pdf.CellFormat(0, 7, tr("Termo de consentimento"), "", 1, "L", false, 0, "")
		pdf.SetFont("Arial", "", 9.5)
		pdf.MultiCell(0, 5, tr(termBody), "", "L", false)
	}

	pdf.Ln(5)
	pdf.SetFont("Arial", "B", 12)
	pdf.CellFormat(0, 7, tr("Assinatura e trilha de evidencia"), "", 1, "L", false, 0, "")
	if len(ink) > 0 {
		imgName := "sig-" + inviteID
		pdf.RegisterImageOptionsReader(imgName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(ink))
		if pdf.Ok() {
			pdf.ImageOptions(imgName, 15, pdf.GetY()+1, 75, 25, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			pdf.Ln(27)
		}
	}
	pdf.SetFont("Arial", "", 8.5)
	pdf.SetTextColor(70, 70, 70)
	pdf.CellFormat(0, 4.5, tr("Assinado por: "+signerName), "", 1, "L", false, 0, "")
	pdf.CellFormat(0, 4.5, tr("Timestamp UTC: "+submittedAt.UTC().Format(time.RFC3339)), "", 1, "L", false, 0, "")
	if clientIP != "" {
		pdf.CellFormat(0, 4.5, tr("IP de envio: "+clientIP), "", 1, "L", false, 0, "")
	}
	pdf.CellFormat(0, 4.5, tr("SHA-256 evidencia: "+hex.EncodeToString(evDigest)), "", 1, "L", false, 0, "")
	pdf.CellFormat(0, 4.5, tr("Identificador do registro: "+inviteID), "", 1, "L", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, "", err
	}
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO care_audit(clinic_id,client_id,actor_id,case_id,action)
 VALUES($1,$2,$3,nullif($4,''),'remote_invite.pdf_exported')`, clinicID, clientID, actorID, caseID)

	filename := fmt.Sprintf("anamnese-%s.pdf", inviteID)
	return buf.Bytes(), filename, nil
}

