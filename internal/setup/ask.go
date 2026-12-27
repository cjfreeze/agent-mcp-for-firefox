package setup

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

func canAsk() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

var answers = bufio.NewReader(os.Stdin)

func ask(question string) (string, error) {
	fmt.Print(question)
	answer, err := answers.ReadString('\n')
	return strings.TrimSpace(answer), err
}

func confirm(question string) (bool, error) {
	answer, err := ask(question + " [y/N] ")
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), err
}

// choose returns the only choice, or asks. option is the one that answers the
// question without asking.
func choose[T fmt.Stringer](what, option string, choices []T) (T, error) {
	var none T
	if len(choices) == 1 {
		return choices[0], nil
	}
	var list strings.Builder
	for i, choice := range choices {
		fmt.Fprintf(&list, "  %d. %v\n", i+1, choice)
	}
	if !canAsk() {
		return none, fmt.Errorf("there is more than one %s. Choose with %s:\n%s", what, option, list.String())
	}
	fmt.Print(list.String())
	answer, err := ask(fmt.Sprintf("Which %s? ", what))
	if err != nil {
		return none, err
	}
	number, err := strconv.Atoi(answer)
	if err != nil || number < 1 || number > len(choices) {
		return none, errors.New("that is not one of the numbers. Nothing was changed")
	}
	return choices[number-1], nil
}
