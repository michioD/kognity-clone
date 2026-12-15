package drills

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
)

type QuickQuestion struct {
	ID      string    `json:"id"`
	Course  string    `json:"course"`
	Prompt  string    `json:"prompt"`
	Choices [4]string `json:"choices"`

	Skill       string `json:"-"`
	Correct     int    `json:"-"`
	Explanation string `json:"-"`
}

// QuickQuestions uses short checks and distractors based on common mistakes.
func QuickQuestions() []QuickQuestion {
	var questions []QuickQuestion
	add := func(course, skill, variant, prompt, why string, choices [4]string) {
		question := QuickQuestion{ID: skill + "-" + variant, Course: course, Skill: skill, Prompt: prompt, Choices: choices, Explanation: why}
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(question.ID))
		rng := rand.New(rand.NewPCG(hash.Sum64(), 7))
		rng.Shuffle(len(choices), func(i, j int) {
			question.Choices[i], question.Choices[j] = question.Choices[j], question.Choices[i]
		})
		for i, choice := range question.Choices {
			if choice == choices[0] {
				question.Correct = i
			}
		}
		questions = append(questions, question)
	}
	decimal := func(a, b, c, d int) [4]string {
		return [4]string{fmt.Sprint(a), fmt.Sprint(b), fmt.Sprint(c), fmt.Sprint(d)}
	}
	for i := 0; i < 16; i++ {
		variant := fmt.Sprint(i)
		low, high := 2+i%8, 10+i/2
		hexValue := 16*high + low
		add("is1200", "hex-place-value", variant,
			fmt.Sprintf("What is `0x%X` in decimal?", hexValue),
			fmt.Sprintf("The left digit is worth 16 times its value. $%d \\times 16 + %d = %d$.", high, low, hexValue),
			decimal(hexValue, 16*low+high, 10*high+low, 16*high))
		n := 2 + i*3
		add("is1200", "twos-complement", variant,
			fmt.Sprintf("An 8-bit signed two’s complement register contains `0x%02X`. What integer does it represent?", 256-n),
			fmt.Sprintf("The high bit is set. Subtract 256 from the unsigned value. $%d - 256 = %d$.", 256-n, -n),
			decimal(-n, 256-n, n, -n-1))
		first, next := 16+i, 128+2*i
		add("is1200", "byte-order", variant,
			fmt.Sprintf("A 16-bit little-endian value starts at address `0x1000`. The byte there is `0x%02X`. The next byte is `0x%02X`. What is the value?", first, next),
			"Little-endian puts the least significant byte at the lowest address.",
			[4]string{fmt.Sprintf("0x%02X%02X", next, first), fmt.Sprintf("0x%02X%02X", first, next), fmt.Sprintf("0x00%02X", next), fmt.Sprintf("0x%02X00", first)})
		stack := 0x1000 + 16*i
		add("is1200", "stack-pointer", variant,
			fmt.Sprintf("On x86-64, `RSP = 0x%04X`. What is `RSP` after a single `push rax`?", stack),
			"The stack grows downward. Pushing a 64-bit register subtracts eight bytes from `RSP`.",
			[4]string{fmt.Sprintf("0x%04X", stack-8), fmt.Sprintf("0x%04X", stack+8), fmt.Sprintf("0x%04X", stack-4), fmt.Sprintf("0x%04X", stack)})
		reward, later := 1+i%4, 6+2*(i/4)
		add("el2805", "discounted-return", variant,
			fmt.Sprintf("An episode gives rewards $%d$ now and $%d$ one step later. With $\\gamma=0.5$, what is the return from now?", reward, later),
			fmt.Sprintf("Count the first reward in full and discount the second once. $%d + 0.5 \\times %d = %d$.", reward, later, reward+later/2),
			decimal(reward+later/2, reward+later, reward, reward+later*2))
		states, actions := 2+i%4, 2+i/4
		policies := 1
		for range states {
			policies *= actions
		}
		product := states * actions
		if product == policies {
			product--
		}
		add("el2805", "stationary-policy", variant,
			fmt.Sprintf("An MDP has %d states and %d actions available in every state. How many deterministic stationary policies are there?", states, actions),
			fmt.Sprintf("A policy chooses one action independently in each state. There are $%d^{%d} = %d$ choices.", actions, states, policies),
			decimal(policies, product, policies+1, actions))
		value, best := 4+i/4, i%4
		values := [4]int{value, value - 1, value - 2, value - 3}
		actionsByValue := [4]string{"Action A", "Action B", "Action C", "Action D"}
		values[0], values[best] = values[best], values[0]
		actionsByValue[0], actionsByValue[best] = actionsByValue[best], actionsByValue[0]
		add("el2805", "greedy-action", variant,
			fmt.Sprintf("At one state, four actions have values $Q(A)=%d$, $Q(B)=%d$, $Q(C)=%d$, and $Q(D)=%d$. Which action is greedy?", values[0], values[1], values[2], values[3]),
			"A greedy action maximizes the estimated action value at the current state.", actionsByValue)
		p, q := 1+i%4, 1+i/4
		add("el2805", "transition-probability", variant,
			fmt.Sprintf("An action can lead to three states. Two transition probabilities are $0.%d$ and $0.%d$. What is the third?", p, q),
			"The probabilities of all possible next states add to 1.",
			[4]string{fmt.Sprintf("0.%d", 10-p-q), fmt.Sprintf("0.%d", 9-p-q), fmt.Sprintf("0.%d", 11-p-q), "1.0"})
	}
	return questions
}
