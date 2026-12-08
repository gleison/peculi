package validation

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// This probe validates the proposed format, not the production importer/domain.
var headers = map[string]string{
	"categorias":        "codigo;nome;objetivo_valor;objetivo_moeda;objetivo_data",
	"investimentos":     "codigo;nome;tipo;moeda;pais;bolsa;simbolo;categoria_codigo;metodo_avaliacao;emissor;data_contratacao;vencimento;indexador;percentual_indexador;taxa_anual",
	"posicoes_iniciais": "investimento_codigo;data_base;quantidade;custo_remanescente;moeda;origem_custo;historico_completo;observacoes",
	"movimentacoes":     "id_externo;investimento_codigo;tipo;data;ordem;quantidade;preco_unitario;valor_bruto;moeda;taxas;imposto_retido;data_imposto;pais_imposto;cambio_efetivo_brl;custo_baixado;observacoes",
	"avaliacoes":        "investimento_codigo;data_base;valor;moeda;reflete_movimentos_ate_data;reflete_movimentos_ate_ordem;observacoes",
	"eventos":           "id_externo;investimento_codigo;tipo;data;ordem;razao_antes;razao_depois;valor_recebido;custo_baixado;moeda;observacoes",
}
var decimalSyntax = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func checkDecimal(s string, scale int) error {
	if !decimalSyntax.MatchString(s) {
		return fmt.Errorf("invalid decimal %q", s)
	}
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s)-i-1 > scale {
		return fmt.Errorf("scale exceeded: %q", s)
	}
	return nil
}
func parseCSV(family, input string) ([]map[string]string, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(input, "\ufeff")))
	r.Comma = ';'
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	if strings.Join(header, ";") != headers[family] {
		return nil, fmt.Errorf("unexpected header")
	}
	r.FieldsPerRecord = len(header)
	var rows []map[string]string
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		m := map[string]string{}
		for i, name := range header {
			m[name] = row[i]
		}
		rows = append(rows, m)
	}
	return rows, nil
}
func TestCSVFixtures(t *testing.T) {
	all := map[string][]map[string]string{}
	money := map[string]bool{"objetivo_valor": true, "valor": true, "custo_remanescente": true, "valor_bruto": true, "taxas": true, "imposto_retido": true, "custo_baixado": true, "valor_recebido": true}
	for family := range headers {
		b, err := os.ReadFile(filepath.Join("fixtures", family+".csv"))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := parseCSV(family, string(b))
		if err != nil {
			t.Fatalf("%s: %v", family, err)
		}
		all[family] = rows
		for i, row := range rows {
			for k, v := range row {
				if v == "" {
					continue
				}
				if strings.HasPrefix(k, "data") || k == "vencimento" || k == "objetivo_data" || k == "reflete_movimentos_ate_data" {
					if _, err := time.Parse("2006-01-02", v); err != nil {
						t.Fatalf("%s:%d:%s: %v", family, i+2, k, err)
					}
				}
				if money[k] {
					if err := checkDecimal(v, 2); err != nil {
						t.Fatalf("%s:%d:%s: %v", family, i+2, k, err)
					}
				}
				if k == "quantidade" || k == "preco_unitario" || k == "cambio_efetivo_brl" {
					if err := checkDecimal(v, 8); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	categories := map[string]bool{}
	for _, r := range all["categorias"] {
		categories[r["codigo"]] = true
	}
	investments := map[string]string{}
	for _, r := range all["investimentos"] {
		if !categories[r["categoria_codigo"]] {
			t.Fatal("missing category", r)
		}
		investments[r["codigo"]] = r["moeda"]
	}
	for _, family := range []string{"posicoes_iniciais", "movimentacoes", "avaliacoes", "eventos"} {
		for _, r := range all[family] {
			currency, ok := investments[r["investimento_codigo"]]
			if !ok || currency != r["moeda"] {
				t.Fatal("missing investment/currency mismatch", r)
			}
		}
	}
}
func TestCSVFormatRejections(t *testing.T) {
	h := headers["categorias"]
	tests := []struct {
		name, input string
		valid       bool
	}{
		{"BOM", "\ufeff" + h + "\nCAT;Teste;;;\n", true},
		{"quoted separator", h + "\nCAT;\"Teste; com separador\";;;\n", true},
		{"quoted newline", h + "\nCAT;\"Teste\ncom quebra\";;;\n", true},
		{"extra column", h + "\nCAT;Teste;;;;\n", false},
		{"missing column", h + "\nCAT;Teste;;\n", false},
		{"wrong header", "nome;codigo;objetivo_valor;objetivo_moeda;objetivo_data\n", false},
		{"duplicated header", "codigo;codigo;objetivo_valor;objetivo_moeda;objetivo_data\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseCSV("categorias", tt.input)
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v err=%v", tt.valid, err)
			}
		})
	}
	for _, s := range []string{"1,23", "1e3", "-1.00", "01.00", "1.001"} {
		if checkDecimal(s, 2) == nil {
			t.Fatal("should reject", s)
		}
	}
	for _, s := range []string{"0", "0.00", "100.01"} {
		if err := checkDecimal(s, 2); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := time.Parse("2006-01-02", "2026-02-30"); err == nil {
		t.Fatal("invalid date accepted")
	}
}
