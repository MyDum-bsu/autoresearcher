package tablecheck

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestTableLabels(t *testing.T) {
	const tab = `\begin{table}\label{tab:a}\begin{tabular}{r}1\\\end{tabular}\end{table}`
	tex := `\\begin{table} % \begin{table}\label{tab:ignored}
\\% \input{ignored}
\label{sec:tables}\% ` + tab + "\r\n" + strings.Replace(tab, "tab:a", "tab:b", 1)
	if got, err := TableLabels(tex); err != nil || !slices.Equal(got, []string{"tab:a", "tab:b"}) {
		t.Fatalf("labels = %q, err = %v", got, err)
	}
	for _, bad := range []string{
		`\input{data}`, `\include{paper}`, `\table`, `\tabular`, `\begin{tabular}{r}1\end{tabular}`,
		`\begin{tabularx}`, `\begin{longtable}`, `\begin{table*}`, `\begin{table}` + tab + `\end{table}`,
		`\tabularx`, `\longtable`, `\table1`,
		`\begin{table}\label{tab:a}\end{table}`, `\end{tabular}`, `\end{table}`, `\begin{table}`,
		strings.Replace(tab, `\label{tab:a}`, "", 1), strings.Replace(tab, "tab:a", "fig:a", 1),
		strings.Replace(tab, `\label`, `\label{tab:b}\label`, 1), strings.Replace(tab, `\label`, `\label{}\label`, 1),
		strings.Replace(tab, `\end{tabular}`, `\begin{tabular}\end{tabular}`, 1), tab + tab,
		`\% \begin{table}`, `\\\begin{table}`,
	} {
		if labels, err := TableLabels(bad); err == nil {
			t.Errorf("accepted %q: %q", bad, labels)
		}
	}
}

func TestUncommentTeXPhysicalLines(t *testing.T) {
	const tex = "a% hidden\r\n\\%b% hidden\r\\begin{theorem}\n% ignored\r\\end{theorem}"
	if got := UncommentTeX(tex); got != "a\n\\%b\n\\begin{theorem}\n\n\\end{theorem}" {
		t.Fatalf("incorrect physical lines: %q", got)
	}
}

func TestUnconditionalTeXDenials(t *testing.T) {
	for _, name := range strings.Fields(`let futurelet UseName ExpandArgs NewEnvironmentCopy RenewEnvironmentCopy DeclareEnvironmentCopy
		NewCommandCopy RenewCommandCopy DeclareCommandCopy IfFileExists csuse csdef csgdef csedef csxdef cslet letcs
		newrobustcmd renewrobustcmd providerobustcmd AtBeginEnvironment BeforeBeginEnvironment LetLtxMacro halign expandafter
		spnewtheorem newmdtheoremenv newtcbtheorem NewTcbTheorem declaretheoremstyle directlua latelua everyeof lccode uccode
		lowercase uppercase active mathcode chardef import subimport subfile includefrom verbatiminput lstinputlisting immediate
		theorem lemma proposition corollary definition conjecture claim fact assumption proof thm lem prop cor defn conj table tabular endCustom`) {
		cmd := `\` + name
		for _, tex := range []string{cmd, `\def\wrap{` + cmd + `}`, `\newcommand{\wrap}{` + cmd + `}`} {
			if _, err := TableLabels(tex); !errors.Is(err, ErrUnsupportedTeX) || !UnsupportedEnvironment(tex) {
				t.Errorf("did not reject %q in both checks: %v", tex, err)
			}
		}
		if _, err := TableLabels(`\` + cmd + ` % ` + cmd); err != nil {
			t.Errorf("rejected escaped or commented %q: %v", cmd, err)
		}
	}
}

func TestTableLabelsRejectHiddenTeX(t *testing.T) {
	for _, tex := range []string{
		`\InputIfFileExists{fig.tex}{}{}`, `\@@input fig.tex`, `\makeatletter`, `\scantokens{code}`,
		`\openin1=fig`, `\openout1=fig`, `\newwrite\f`, `\immediate\write18{code}`, `\filecontents`,
		`\begin{filecontents}{hidden.tex}`, "\\begin%\n {filecontents*}{other}", `\ExplSyntaxOn`,
		`\csname table\endcsname`, `\catcode`, `^^5cinput`, `\newenvironment{hidden}{}{}`,
		`\let\mythm\newtheorem{}\mythm{foo}{Lemma}`, `\let\alias=\begin{table}`, `\let\endfoo\relax`,
		`\let\oldR=\R`, `\futurelet\alias\next\foo`, `\let\mycite\cite`, `\def\doalias#1#2{\let#1#2}`, `\def\mylet{\let}`,
		`\UseName{begin}{theorem}`, `\NewEnvironmentCopy{hidden}{theorem}`, `\NewCommandCopy{\mycite}{\cite}`,
		`\csuse{begin}{table}`, `\halign{#&#\cr 1&2\cr}`, `\thm Hidden\endthm`, "% hidden\r\\begin{filecontents}{fig.tex}",
		`\newtheorem{custom}{Lemma}\custom`, `\newtheorem{custom}{Lemma}\newcommand{\wrap}{\custom}`,
		`\newcommand{\wrap}{\custom}\newtheorem{custom}{Lemma}`, `\newcommand{\wrap}{\endcustom}`,
		`\declaretheorem[name=Lemma]{custom}\def\wrap{\custom}`, `\newcommand{\a}\relax\newcommand{\b}{\begin{theorem}}`,
		`\renewcommand*\a[1]x{unrelated}`, `\providecommand{\a}[1][{x}]\relax{unrelated}`,
		`\NewDocumentCommand\a{}\relax\NewDocumentCommand\b{}{\begin{theorem}}`,
		`\NewDocumentCommand\a m{\relax}\NewDocumentCommand\b{}{\begin{theorem}}`,
		`\def\a[{\relax}]\newcommand{\b}{\begin{theorem}}`,
		`\newcommand{\a}[1][a[b]{\relax}]\newcommand{\b}{\begin{theorem}}`,
		`\NewExpandableDocumentCommand\wrap{}{\begin{theorem}}`,
		`\NewDocumentCommand\a{}\relax{other}`, `\NewDocumentCommand\a m{}{other}`, `\def\a\def\b{}`,
		`\newtheorem{custom}{Lemma}\let\myalias\custom`, `\declaretheorem[name=Lemma]{custom}\futurelet\alias\next\custom`,
		`\futurelet\foo\next\declaretheorem{hidden}`, `\futurelet\foo\next\def`, `\let\alias\newcommand`,
		`\def\wrap#1{\begin{#1}}`, `\edef\wrap{\end{foo}}`, `\gdef\endfoo{}`, `\xdef\wrap{\newtheorem{foo}{Foo}}`,
		`\newcommand*{\endfoo}{}`, `\renewcommand\wrap[1][{x}]{\begin{foo}}`, `\providecommand{\wrap}{\end{foo}}`,
		`\NewDocumentCommand\wrap{m}{\begin{#1}}`, `\RenewDocumentCommand{\wrap}{m}{\declaretheorem{#1}}`,
		`\ProvideDocumentCommand{\endfoo}{}{}`, `\DeclareRobustCommand{\wrap}{\newtheorem{foo}{Foo}}`,
	} {
		if _, err := TableLabels(tex); !errors.Is(err, ErrUnsupportedTeX) || !UnsupportedEnvironment(tex) {
			t.Errorf("expected unsupported TeX for %q: %v", tex, err)
		}
	}
	for _, tex := range []string{
		`% \makeatletter \begin{filecontents}`, `\\input{ignored}`, `\\begin{filecontents*}`, `% \let\oldR=\R`,
		`\newtheorem{custom}{Claim}\begin{custom}Text\end{custom}`, `\newcommand*\foo[1][{{x]}y}]{#1}`,
		`\def\a[{\relax}`, `\newcommand{\a}[1][a[b]{\relax}`, `\DeclareExpandableDocumentCommand{\a}{O{{x}}}{\def\b{#1}}`,
		"\\providecommand {\\foo } [1] % default\r[{\\]}] {#1}\\begin{theorem}Text\\end{theorem}",
		`\newtheorem{claim}{Claim}\declaretheorem[name=Example]{example}`, `\newcommand{\R}{\mathbb{R}}`,
		`\begin{tikzpicture}\draw (0,0)--(1,1);\end{tikzpicture}\includegraphics{figure_inputs/plot.pdf}`,
	} {
		if labels, err := TableLabels(tex); err != nil || len(labels) != 0 {
			t.Errorf("rejected %q: %q, %v", tex, labels, err)
		}
	}
}
