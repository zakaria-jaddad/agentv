NAME1		= agentv
SRC			= ./cmd/agentv

.PHONY: all clean fclean re

all: $(NAME1)

$(NAME1):
	go build -race -ldflags="-s -w" -o $@ $(SRC)

clean:
	$(RM) *.out *.coverprofile profile.cov *.test

fclean: clean
	$(RM) $(NAME1) $(NAME2)

re: fclean all
