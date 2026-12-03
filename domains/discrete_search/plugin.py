"""Starter contract for CayleyPy-style generator-word search in a finite group."""

from engine.domain_spec import ContractOnlyPlugin


class DiscreteSearchPlugin(ContractOnlyPlugin):
    name = "discrete_search"
    problem_families = ("cayley_word_distance", "finite_cayley_graph_diameter")
    contract = (
        "Pin the finite group, ordered generators, inverse moves, multiplication side, "
        "source and target. With unit move costs, replay a generator word to establish "
        "an upper bound on distance; claim shortest length only with a matching lower "
        "bound (e.g. exhaustive BFS layers). For asymmetric generators use directed "
        "distance; report unreachable targets separately. A sampled maximum distance "
        "is not an upper bound on diameter. No CayleyPy dataset or checker is bundled."
    )
