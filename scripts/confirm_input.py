#!/usr/bin/env python3

import sys


def main() -> int:
    print("This script tests interactive input and output capture.")
    print("The text above the prompt should appear in the ticket work notes.")
    print("Enter Y or N to finish the test.")
    while True:
        print("Type Y or N: ", end="", flush=True)
        response = sys.stdin.readline()
        if response == "":
            print("\nInput ended before a response.", file=sys.stderr)
            return 1

        answer = response.strip().upper()
        if answer in {"Y", "N"}:
            print(f"\nResponse: {answer}")
            print("Valid response received.")
            return 0

        print("\nPlease enter Y or N.")


if __name__ == "__main__":
    raise SystemExit(main())
